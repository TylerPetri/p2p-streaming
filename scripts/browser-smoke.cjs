// Run with Node, playwright-core, Chromium, and a built stream executable.
const assert = require("node:assert/strict");
const {spawn} = require("node:child_process");
const {mkdtemp, rm} = require("node:fs/promises");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const readline = require("node:readline");
const {chromium} = require("playwright-core");

async function availablePort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const {port} = server.address();
  await new Promise(resolve => server.close(resolve));
  return port;
}

async function main() {
  const dir = await mkdtemp(path.join(os.tmpdir(), "stream-smoke-"));
  const children = [];
  let browser, creator, viewer;
  async function start(role, args) {
    const child = spawn(process.env.STREAM_BIN || "./dist/stream", ["-role", role, "-state", path.join(dir, role), ...args],
      {stdio: ["ignore", "pipe", "inherit"]});
    children.push(child);
    const lines = readline.createInterface({input: child.stdout});
    return new Promise((resolve, reject) => {
      const timeout = setTimeout(() => reject(new Error(role + " startup timed out")), 5000);
      child.once("error", reject);
      lines.once("close", () => {
        clearTimeout(timeout);
        reject(new Error(role + " exited before printing its address"));
      });
      lines.once("line", line => {
        clearTimeout(timeout);
        resolve(line);
      });
    });
  }
  async function join(page, name, link) {
    if (await page.locator("#join").isHidden()) await page.locator("#openAnother").click();
    await page.locator("#name").fill(name);
    await page.locator("#link").fill(link);
    await page.getByRole("button", {name: "Open invite"}).click();
    await page.getByText("Network connected", {exact: true}).waitFor();
  }
  try {
    const addr = "127.0.0.1:" + await availablePort();
    const network = await start("seed", ["-bind", addr, "-advertise", addr]);
    const creatorURL = await start("creator", ["-allow-loopback", "-stun", ""]);
    const viewerURL = await start("viewer", ["-allow-loopback", "-stun", ""]);
    browser = await chromium.launch({
      executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
      args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream",
        "--autoplay-policy=no-user-gesture-required"]
    });
    creator = await browser.newPage({permissions: ["camera", "microphone"]});
    viewer = await browser.newPage();
    await viewer.addInitScript(() => {
      const instances = [];
      const Original = window.RTCPeerConnection;
      window.RTCPeerConnection = class extends Original {
        constructor(config) {
          super(config);
          instances.push(this);
        }
      };
      window.testPeerConnections = instances;
    });
    await creator.goto(creatorURL);
    await viewer.goto(viewerURL);
    await join(creator, "Creator smoke", network);
    await creator.getByRole("button", {name: "Start broadcast"}).click();
    await creator.getByRole("button", {name: "Share stream"}).click();
    const stream = await creator.locator("#shareLink").inputValue();
    assert.match(stream, /^p2pstream:\/\/v1\//);
    await creator.waitForFunction(() => document.querySelector("#qr").naturalWidth === 512);
    await creator.getByRole("button", {name: "Done"}).click();

    await creator.locator("#viewers").getByText("Estimated viewers: 0").waitFor();
    await join(viewer, "Viewer smoke", stream);
    await viewer.waitForFunction(async () => {
      const video = document.querySelector("video");
      if (video.videoWidth === 0 || video.paused) return false;
      const pc = window.testPeerConnections.at(-1);
      const stats = [...(await pc.getStats()).values()];
      const pair = stats.find(s => s.id === stats.find(t => t.type === "transport")?.selectedCandidatePairId);
      return pair && [pair.localCandidateId, pair.remoteCandidateId].every(id =>
        stats.find(s => s.id === id)?.candidateType === "host") &&
        stats.some(s => s.type === "inbound-rtp" && s.kind === "video" && s.framesDecoded > 0) &&
        stats.some(s => s.type === "inbound-rtp" && s.kind === "audio" && s.totalAudioEnergy > 0);
    }, null, {timeout: 15000});
    await creator.locator("#viewers").getByText("Estimated viewers: 1").waitFor();
    await viewer.getByRole("button", {name: "Leave stream"}).click();
    await creator.locator("#viewers").getByText("Estimated viewers: 0").waitFor();
    await join(viewer, "Viewer smoke", network);
    await viewer.getByRole("button", {name: "People", exact: true}).click();
    await viewer.getByText("Creator smoke", {exact: true}).waitFor();
    await viewer.getByRole("button", {name: "Live", exact: true}).click();
    await viewer.getByText(/Creator smoke.*Estimated viewers: 0/).waitFor();
    await creator.getByRole("button", {name: "Stop broadcast"}).click();
    await viewer.getByText("No live streams", {exact: true}).waitFor();
    console.log("PASS: network invite, People and Live, rendered QR, pasted stream invite, direct video and audio, viewer count 0 → 1 → 0, and stop.");
  } catch (error) {
    for (const [name, page] of [["creator", creator], ["viewer", viewer]]) {
      if (page) console.error(name + " status:", await page.locator("#status").textContent({timeout: 2000}).catch(() => "unavailable"));
    }
    throw error;
  } finally {
    if (browser) await browser.close();
    await Promise.all(children.map(child => new Promise(resolve => {
      if (child.exitCode !== null || child.signalCode !== null || !child.pid) return resolve();
      child.once("close", resolve);
      child.kill();
    })));
    await rm(dir, {recursive: true, force: true});
  }
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
