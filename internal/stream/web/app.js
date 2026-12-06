"use strict";

const $ = id => document.getElementById(id);
const video = $("video");
let state = {live: [], people: []};
let localMedia;
let call;
let automaticTarget = "";
let updating = false;
let changingInvite = false;
let editingInvite = false;
let busyMedia = false;
let lastDirectory = "";
const retired = new Set();

function status(message) { $("status").textContent = message; }

async function action(kind, fields = {}, keepalive = false) {
  const response = await fetch("/api/action", {
    method: "POST",
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify({kind, ...fields}),
    keepalive
  });
  if (!response.ok) throw new Error((await response.text()).trim());
}

function report(error) { status(error.message); }

function removeCall(message = "", notify = true) {
  if (!call) return;
  const old = call;
  call = undefined;
  clearTimeout(old.timeout);
  clearTimeout(old.disconnected);
  old.pc.close();
  if (state.role === "viewer") {
    video.srcObject = null;
    action("watching", {}, true).catch(() => {});
  }
  if (notify) action("bye", old.fields, true).catch(() => {});
  if (message) status(message);
  renderMedia();
}

function connectionFor(fields, onTrack) {
  const pc = new RTCPeerConnection({
    iceServers: state.stun ? [{urls: state.stun}] : [],
    bundlePolicy: "max-bundle"
  });
  const current = {pc, fields, playing: false, remoteMedia: new MediaStream()};
  call = current;
  pc.ontrack = event => onTrack?.(current, event.track);
  pc.onconnectionstatechange = () => {
    if (call !== current) return;
    switch (pc.connectionState) {
      case "connected":
        clearTimeout(current.timeout);
        clearTimeout(current.disconnected);
        if (!current.playing) status(state.role === "creator" ? "Viewer connected directly." : "Connected directly. Waiting for playback…");
        break;
      case "failed":
        removeCall("Direct media connection failed. Check both networks and try again.");
        break;
      case "disconnected":
        current.disconnected = setTimeout(() => {
          if (call === current) removeCall("Direct media connection was lost.");
        }, 5000);
        break;
    }
  };
  current.timeout = setTimeout(() => {
    if (call === current) removeCall("Direct connection timed out. The peer, signaling path, or network may be unreachable.");
  }, 24000);
  renderMedia();
  return current;
}

// Send a complete SDP after bounded ICE gathering. No trickle or relay in v1.
async function localDescription(current, description) {
  const {pc} = current;
  await pc.setLocalDescription(description);
  if (pc.iceGatheringState !== "complete") {
    await new Promise(resolve => {
      const done = () => {
        clearTimeout(timeout);
        pc.removeEventListener("icegatheringstatechange", check);
        resolve();
      };
      const check = () => { if (pc.iceGatheringState === "complete") done(); };
      const timeout = setTimeout(done, 5000);
      pc.addEventListener("icegatheringstatechange", check);
    });
  }
  if (call !== current) return null;
  const sdp = pc.localDescription.sdp;
  if (!sdp.includes("\na=candidate:")) {
    throw new Error("No direct media candidates found. Check local network access and try again.");
  }
  return sdp;
}

async function watch(item) {
  if (state.role !== "viewer" || item.id === state.id) return;
  removeCall();
  const callID = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, "0")).join("");
  const current = connectionFor({to: item.id, stream: item.stream, call: callID}, (active, track) => {
    if (call !== active) return;
    active.remoteMedia.addTrack(track);
    if (video.srcObject !== active.remoteMedia) video.srcObject = active.remoteMedia;
    video.play().catch(() => status("Press Play to start live video and audio."));
  });
  video.muted = false;
  current.pc.addTransceiver("video", {direction: "recvonly"});
  current.pc.addTransceiver("audio", {direction: "recvonly"});
  status("Connecting directly…");
  try {
    const sdp = await localDescription(current, await current.pc.createOffer());
    if (sdp) await action("offer", {...current.fields, sdp});
  } catch (error) {
    if (call === current) removeCall(error.message);
  }
}

async function handleSignal(signal) {
  if (signal.kind === "bye") {
    retired.add(signal.call);
    if (retired.size > 128) retired.delete(retired.values().next().value);
  }
  if (call && signal.from === call.fields.to && signal.call === call.fields.call && signal.stream === call.fields.stream) {
    if (signal.kind === "bye") removeCall("The peer left the stream.", false);
    if (signal.kind === "answer" && state.role === "viewer" && call.pc.signalingState === "have-local-offer") {
      await call.pc.setRemoteDescription({type: "answer", sdp: signal.sdp});
    }
    return;
  }
  const live = state.live.find(item => item.id === state.id);
  if (signal.kind !== "offer" || call || retired.has(signal.call) || !localMedia || signal.stream !== live?.stream) return;
  const current = connectionFor({to: signal.from, stream: signal.stream, call: signal.call});
  try {
    await current.pc.setRemoteDescription({type: "offer", sdp: signal.sdp});
    for (const track of localMedia.getTracks()) current.pc.addTrack(track, localMedia);
    const sdp = await localDescription(current, await current.pc.createAnswer());
    if (sdp) await action("answer", {...current.fields, sdp});
  } catch (error) {
    if (call === current) removeCall(error.message);
  }
}

function renderMedia() {
  const creator = state.role === "creator";
  const self = state.live.find(item => item.id === state.id);
  $("media").hidden = !state.id;
  $("start").hidden = !creator || !!localMedia;
  $("start").disabled = busyMedia || !state.connected;
  $("stop").hidden = !creator || !localMedia;
  $("stop").disabled = busyMedia;
  $("shareStream").hidden = !self || !creator || !localMedia;
  $("leave").hidden = creator || !call;
  $("viewers").hidden = !self || !creator;
  $("viewers").textContent = self ? estimated(self.viewers) : "";
  video.hidden = creator ? !localMedia : !call;
}

function estimated(number) { return 'Estimated viewers: ' + number; }

function renderDirectory() {
  const people = [...state.people].sort((a, b) => a.id.localeCompare(b.id));
  const live = [...state.live].sort((a, b) => a.id.localeCompare(b.id));
  const signature = JSON.stringify({people, live});
  $("directory").hidden = !state.id;
  if (signature === lastDirectory) return;
  lastDirectory = signature;
  const liveRows = live.map(item => {
    const li = document.createElement("li");
    li.textContent = item.name + " · " + estimated(item.viewers);
    if (state.role === "viewer" && item.id !== state.id) {
      const button = document.createElement("button");
      button.textContent = "Watch";
      button.onclick = () => watch(item).catch(report);
      li.append(button);
    }
    return li;
  });
  const personRows = people.map(person => {
    const li = document.createElement("li");
    li.textContent = person.name + (person.id === state.id ? " (you)" : "");
    return li;
  });
  const empty = document.createElement("li");
  empty.textContent = "No live streams";
  $("live").replaceChildren(...(liveRows.length ? liveRows : [empty]));
  $("people").replaceChildren(...personRows);
}

async function poll() {
  if (updating || changingInvite) return;
  updating = true;
  try {
    const next = await (await fetch("/api/state")).json();
    if (changingInvite) return;
    state = next;
    $("join").hidden = !!state.id && !editingInvite;
    $("openAnother").hidden = !state.id || editingInvite;
    $("connection").textContent = !state.id ? "" : state.connected ? "Network connected" :
      state.bootstrapOK ? "Network disconnected · reconnecting" :
      state.bootstrapTried ? "Bootstrap peer unreachable · retrying" : "Looking for bootstrap peer";
    renderMedia();
    renderDirectory();
    if (localMedia && !state.streaming && !busyMedia) await stopBroadcast("Broadcast stopped. Start again to go live.");
    const target = state.target;
    if (!call && target?.kind === "stream" && target.stream !== automaticTarget) {
      const item = state.live.find(item => item.id === target.creator && item.stream === target.stream);
      if (item) {
        automaticTarget = target.stream;
        void watch(item).catch(report);
      }
    }
    if (call && state.role === "viewer" && !state.live.some(item => item.id === call.fields.to && item.stream === call.fields.stream)) {
      removeCall("The broadcast is no longer live.");
    }
    for (const signal of state.signals || []) {
      // Do not block directory polling while ICE gathers.
      void handleSignal(signal).catch(error => removeCall(error.message));
    }
  } catch {
    status("Local client unavailable.");
  } finally {
    updating = false;
  }
}

function stopTracks() {
  localMedia?.getTracks().forEach(track => track.stop());
  localMedia = undefined;
  video.srcObject = null;
}

async function stopBroadcast(message) {
  busyMedia = true;
  removeCall();
  stopTracks();
  try {
    await action("stop");
    status(message);
  } catch (error) {
    report(error);
  } finally {
    busyMedia = false;
    renderMedia();
  }
}

$("openAnother").onclick = () => {
  editingInvite = true;
  $("join").hidden = false;
  $("openAnother").hidden = true;
  $("link").focus();
};

$("join").onsubmit = async event => {
  event.preventDefault();
  const link = $("link").value.trim();
  const name = $("name").value.trim();
  changingInvite = true;
  try {
    if (localMedia) await stopBroadcast("Broadcast ended.");
    removeCall();
    await action("join", {link, name});
    localStorage.setItem("streaming-name", name);
    automaticTarget = "";
    editingInvite = false;
    status("Invite opened. Waiting for network announcements…");
  } catch (error) {
    report(error);
  } finally {
    changingInvite = false;
    void poll();
  }
};

$("start").onclick = async () => {
  if (busyMedia || changingInvite) return;
  busyMedia = true;
  renderMedia();
  try {
    localMedia = await navigator.mediaDevices.getUserMedia({video: {facingMode: "user"}, audio: true});
    video.muted = true;
    video.srcObject = localMedia;
    localMedia.getTracks().forEach(track => track.onended = () => {
      if (localMedia) void stopBroadcast("Camera or microphone disconnected.");
    });
    await action("start");
    await poll();
    status("You’re live.");
  } catch (error) {
    stopTracks();
    status("Could not start the camera and microphone broadcast. " + error.message);
  } finally {
    busyMedia = false;
    renderMedia();
  }
};
$("stop").onclick = () => stopBroadcast("Broadcast ended.");
$("leave").onclick = () => removeCall("You left the stream.");

video.addEventListener("playing", () => {
  if (state.role === "viewer" && call) {
    call.playing = true;
    action("watching", {to: call.fields.to, stream: call.fields.stream}).catch(report);
    status("Playing live.");
  }
});
video.addEventListener("pause", () => {
  if (state.role === "viewer" && call?.playing) {
    call.playing = false;
    action("watching").catch(report);
  }
});

function tab(live) {
  $("live").hidden = !live;
  $("people").hidden = live;
  $("showLive").setAttribute("aria-pressed", live);
  $("showPeople").setAttribute("aria-pressed", !live);
}
$("showLive").onclick = () => tab(true);
$("showPeople").onclick = () => tab(false);

function share(kind, link) {
  $("shareTitle").textContent = kind === "stream" ? "Share stream" : "Share network";
  $("shareLink").value = link;
  $("qr").src = "/api/qr?kind=" + kind;
  $("nativeShare").hidden = !window.AndroidShare && !navigator.share;
  $("share").showModal();
}
$("shareNetwork").onclick = () => share("network", state.networkLink);
$("shareStream").onclick = () => share("stream", state.streamLink);
$("copy").onclick = async () => {
  const input = $("shareLink");
  try {
    if (window.AndroidShare) window.AndroidShare.copy(input.value);
    else await navigator.clipboard.writeText(input.value);
    $("copy").textContent = "Copied";
    setTimeout(() => { $("copy").textContent = "Copy link"; }, 1500);
  } catch {
    input.select();
  }
};
$("nativeShare").onclick = () => {
  const text = $("shareLink").value;
  if (window.AndroidShare) window.AndroidShare.send(text);
  else navigator.share({text}).catch(() => {});
};

$("name").value = localStorage.getItem("streaming-name") || "";
const preload = new URL(location.href).hash.slice(1);
if (preload.startsWith("p2pstream://v1/")) $("link").value = preload;
window.addEventListener("pagehide", () => {
  removeCall();
  if (localMedia) {
    stopTracks();
    action("stop", {}, true).catch(() => {});
  }
});
setInterval(poll, 700);
void poll();
