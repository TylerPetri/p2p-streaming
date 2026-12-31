# Lantern · Live challenges across two screens

A Watcher on a laptop asks a Player on a phone to **drift the bends**. The crowd weighs in. The Player can accept, pass, or stop the stream.

[![Two browser views of the same Night Ride challenge. Nova proposes a drift on desktop while the phone shows Pass and Accept.](docs/lantern-night-ride.jpg)](docs/lantern.md)

*One connected Watcher and 417 simulated participants. Two Chromium sessions on one Linux host, using the Night Ride demo and WebM fallback.*

**[Inside the live room](docs/lantern.md)** · [Network roadmap](docs/lantern.md#working-toward-internet-playback) · [Run the public reference](#public-streaming-reference) · [Networking engine](https://github.com/TylerPetri/p2p-networking-project)

I built Lantern to let someone watching a stream shape what happens next. Either device can broadcast. The Mac runs the Rust room in both directions. Switching the camera to a phone takes a QR scan, a matching code and approval on the Mac. The Watcher can chat, react and pitch challenges from the other screen.

The interesting failure case is a slow viewer. The room keeps voting and chat independent of video delivery, caps each viewer’s backlog and can drop down to a fresh frame when video falls behind. [How I tested it →](docs/lantern.md#what-i-verified)

Lantern’s implementation is private. The **public code below** is my earlier one-creator, one-viewer streaming project. It uses the Go SDK for discovery and signaling, with WebRTC in the browser. You can build that project here.

## Public streaming reference

One Android creator broadcasts camera and microphone to one Mac viewer. The creator shares a stream link or QR code. Opening a network invite shows **Live** and **People**. P2P Streaming runs its Go node on each device. The Mac viewer uses a loopback web UI in the browser, and the Android app uses the same UI in a native WebView with device permissions and the Android share sheet.

## Build and install the Android creator

Use Go 1.25.5 or newer, JDK 17 or 21, Gradle 8.11.1, and current Android command-line tools. Point `ANDROID_HOME` at the SDK and put `sdkmanager` and Gradle on PATH. From the repository root, after reviewing the Android SDK license:

```sh
sdkmanager --sdk_root="$ANDROID_HOME" 'platforms;android-35' 'build-tools;35.0.0' 'ndk;27.2.12479018' 'platform-tools'
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.2.12479018"
go install golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
export PATH="$(go env GOPATH)/bin:$PATH"
mkdir -p android/app/libs
GOFLAGS=-buildvcs=false gomobile bind -target=android/arm64,android/amd64 -androidapi=26 \
  -o android/app/libs/stream-mobile.aar ./mobile
gradle -p android assembleDebug
"$ANDROID_HOME/platform-tools/adb" install -r android/app/build/outputs/apk/debug/app-debug.apk
"$ANDROID_HOME/platform-tools/adb" shell am start -n dev.p2pstream/.MainActivity
```

The debug build targets Android 8.0+ on arm64 or x86-64. Enable USB debugging for installation and use an up-to-date Android System WebView. Keep the creator app open during playback. The front camera is used when available. Use Android's **Share** or **Copy link** actions, or scan the displayed QR with a camera that can copy its text.

## Start a bootstrap peer and launch the Mac viewer

On the Mac, install Go 1.25.5 or newer and build the executable from the repository:

```sh
mkdir -p dist
go build -o dist/stream ./cmd/stream
```

For a LAN test, run this in one terminal. Substitute the Mac's current numeric Wi-Fi IP for the example address and allow incoming TCP 9230 in the host firewall if prompted.

```sh
./dist/stream -role seed -bind 0.0.0.0:9230 -advertise 192.168.1.20:9230
```

Copy the printed network invite to the Android phone and use it on the Mac when checking the directory. Keep that peer reachable during the test. The seed is a normal Go engine peer for authenticated bootstrap and gossip and can run on either an existing reachable host or a separate host. It requires no database and carries no audio or video.

Launch the viewer in a second terminal:

```sh
./dist/stream -open
```

Use **Open another invite** to switch invites when already connected. Paste a network or stream link into **Invite link**, enter a display name, and select **Open invite**. A live stream link opens playback automatically. To launch directly from a copied link on macOS:

```sh
./dist/stream -open -name 'Mac viewer' -invite "$(pbpaste)"
```

If autoplay blocks audio, select **Play** in the video controls. The viewer URL is local to this process. Open a single UI tab per node. Each role persists its identity in its role-specific user config directory (or `-state`), and Android keeps its identity in private app storage.

### Bootstrap and WebRTC settings

- Replacing a seed uses the same network ID and a new invite with the reachable numeric address and pinned bootstrap keys. Get the network ID from the bootstrap peer's launch log, and pass it with `-network` on the new seed. Paste the replacement network invite into both clients before generating new stream links. Existing links carry their original bootstrap hints.
- WebRTC uses host candidates and optionally STUN server-reflexive candidates. Both clients default to `stun:stun.l.google.com:19302`. Use `-stun '<uri>'` on the Mac and `-PstreamStun='<uri>'` when assembling Android to change it. Empty values disable STUN for a LAN-only test. STUN discovers address mappings and does not carry media.
- Both clients need a reachable engine bootstrap. For the cellular test, give both clients an invite to an independently reachable public numeric TCP endpoint with TCP 9230 or another forwarded port. The seed can relay signed signaling even when the creator and viewer have no direct engine session. A working signaling path does not establish a direct media path. Carrier NAT and firewalls can block WebRTC connectivity. The UI reports signaling errors, missing ICE candidates, direct media failure, or timeout.

## Phone-to-Mac acceptance procedure

1. **Same Wi-Fi.** Put the phone and Mac on the same non-isolated Wi-Fi. Start the LAN bootstrap and join its network invite on both devices. Open **People** and verify each client appears with its chosen display name.
2. On Android, select **Start broadcast** and grant camera and microphone permissions. Move in front of the camera and speak. On the Mac, verify the creator appears in **Live** with an estimate of **0**.
3. On Android, select **Share stream**. Transfer the link via the share sheet, or scan the QR with a second camera and copy the decoded text. Paste it into a fresh Mac viewer or use the direct launch command. Confirm the correct stream opens automatically, moving video arrives, and speech is audible. Use headphones on the Mac to avoid feedback.
4. Verify **Estimated viewers: 1** on Android. On the Mac select **Leave stream** and confirm the estimate returns to **0**. Repeat by closing the browser tab instead of clicking Leave to exercise expiry. Stop the broadcast and confirm it disappears from **Live**. Reopen the network invite and verify the directory still works.
5. **Cellular-to-Wi-Fi.** Use a public reachable bootstrap with the Mac on Wi-Fi and the Android phone's Wi-Fi switched off. Repeat steps 1–4 as a separate run. Record bootstrap/discovery and direct media results separately. If discovery works and direct media fails, record the exact UI message and elapsed time. A failure can be expected on some NAT combinations and is a failed playback test for that network.

| Check | Evidence |
| --- | --- |
| Android phone → Mac, same Wi-Fi | **NOT RUN** — physical devices unavailable |
| Android phone → Mac, cellular → Wi-Fi | **NOT RUN** — physical devices and cellular path unavailable |

See [the v1 contracts and SDK limits](docs/protocol.md) for scope, trust, and transport details.

## Run local checks

```sh
go test -race ./...
mkdir -p dist
go build -o dist/stream ./cmd/stream
npm install --prefix /tmp/p2p-streaming-test playwright-core@1.56.1
NODE_PATH=/tmp/p2p-streaming-test/node_modules CHROMIUM="$(command -v chromium)" \
  node scripts/browser-smoke.cjs
```

Point `CHROMIUM` at a Chrome or Chromium executable with direct ICE enabled. The smoke test uses synthetic camera and microphone inputs, loopback SDK nodes, and host-only ICE. It checks both directories, invite entry, QR rendering, direct decoded video and incoming audio energy, viewer count on join and leave, and stream removal on stop.
