# Lantern · Who gets to call the next move?

[Project home](../README.md) · [Public reference protocol](protocol.md) · [Peer networking](https://github.com/TylerPetri/p2p-networking-project)

In **Night Ride**, Nova wants the driver to take the corners sideways. Nova sends a pitch from the laptop. The phone shows the same pitch, the people backing it and the time left. Even if every Watcher votes yes, only the Player can start it.

![Night Ride as a Watcher on the left and a Player on the right, with the same challenge and 53 votes.](lantern-night-ride.jpg)

*Local browser capture with a simulated race. The two screens have different jobs. The Watcher can withdraw the pitch. The Player has the final call.*

## Moving the camera without moving the room

I separated **who broadcasts** from **who hosts the room**. A Rust process on the Mac owns admission, timing, chat, votes, the challenge state and simulated activity. The browser owns capture, playback and media negotiation.

| Flow | Player | Watcher | How it starts |
| --- | --- | --- | --- |
| Mac broadcasts | Mac camera or screen | Phone browser | The Player starts a room and shares its Watcher QR on a trusted local network. |
| Phone broadcasts | Phone camera | Mac browser | The phone redeems a five-minute, single-use invitation. After the codes match and the Mac approves, the Player can preview and start. |

Scanning the Player invitation doesn't turn on the camera. The phone asks for permission after a user action. Preview and broadcast are distinct steps. In this mode the Mac acquires its own Watcher seat. It can send a challenge without gaining the Player's authority to accept it.

Simulated Watchers generate activity inside the room. They never open media connections. The interface counts them separately so I can test a busy conversation with two devices.

## What happens when playback falls behind?

The prototype tries WebRTC with local ICE candidates. If negotiation stalls, the Rust host can forward media. Chat and challenge decisions still refer to the same room. A successful join tells me the invitation worked. To establish how the video traveled, I need transport evidence.

| Path | How it works | Limit |
| --- | --- | --- |
| Direct WebRTC attempt | Browsers exchange a session description and candidates through the room. | No configured STUN or TURN servers in this prototype. |
| WebM fallback | Each viewer has a bounded backlog. A stalled feed can fall back again. | 12 chunks or 3 MiB per viewer, whichever comes first. |
| Snapshot fallback | Viewers share the latest JPEG. A slow viewer skips old frames. | One frame up to 250 KiB, expiring after three seconds. |
| Optional fallback voice | Late audio is discarded to limit drift. | Up to 32 packets or 20 KiB per viewer, with a 900 ms age limit. |

The Mac remains a dependency even if media travels directly. The current wireless phone-camera setup uses a temporary HTTPS helper. That helper can carry signaling and fallback media. This is a private prototype for controlled sessions.

## What I verified

I exercised the release on Linux with separate Chromium sessions and virtual camera and microphone inputs. The screenshot above uses a demo source. The physical-device checks below remain open.

| Test | Observed result |
| --- | --- |
| Phone as Player | Decoded the QR, rejected a claim, scanned again, matched codes, approved capture and joined from the Mac view. |
| Mac as Player | The mobile Watcher joined the same room and interacted with the Player. |
| Social state | Chat, reactions, votes and challenge decisions crossed sessions alongside 417 simulated participants. |
| Seat limits | Four connected Watcher sessions with the simulated crowd. A fifth was refused. |
| Slow and mixed playback | Three WebM viewers and one JPEG viewer decoded frames. Pause produced black frames and resume restored the picture. |
| Direct browser media | Unverified. In this environment Chromium gathered no ICE candidates. Both browser directions played via WebM. |
| Physical devices and carrier networks | Still to test on a MacBook and phone, first over Wi-Fi and then across networks. |

The release passed 39 Rust tests, Clippy, nine JavaScript model tests, five API and launcher suites and five browser suites. A green browser run includes working fallback. It cannot establish internet reachability.

## Working toward internet playback

1. **Start with a physical pair.** Run both directions on a MacBook and phone on the same Wi-Fi. Measure time to first decoded picture, inbound audio, reconnection, and what happens when the Player locks the screen or revokes capture. Verify that ending the session stops playback and rejects old invitations.
2. **Give the phone an independent entry point.** Serve the web client over [HTTPS](https://developer.mozilla.org/en-US/docs/Web/API/MediaDevices/getUserMedia). A QR opens a short-lived invitation. A small authenticated rendezvous service handles approval and signaling. Move room authority off the compulsory Mac host so a phone can create a room on its own.
3. **Measure the media route.** Add [STUN and TURN](https://webrtc.org/getting-started/peer-connections) with short-lived relay credentials. Use the [selected ICE pair](https://www.w3.org/TR/webrtc-stats/#dom-rtctransportstats-selectedcandidatepairid) and decoded frame counters to distinguish direct, relayed and failed calls. Recheck on network changes. Keep IP addresses, invites and session descriptions out of telemetry.
4. **Test adverse networks.** Repeat with home Wi-Fi against cellular, a forced relay, blocked UDP and a mid-stream Wi-Fi handoff. Track direct success separately from total playback success. Budget for relay bandwidth. Offer relay-only playback for people who need to keep their network address private from peers.
5. **Grow by measured uplink.** Start with a direct pair. Load-test real receivers, battery use and thermal limits. When extra uploads strain the phone, switch larger rooms to a [selective forwarding unit](https://docs.livekit.io/reference/internals/livekit-sfu/). Label forwarded sessions separately. Exercise cooldowns, blocking, reporting, removal, consent and stop controls before opening discovery to strangers.

## Where the public code fits

[The Go reference](../README.md#public-streaming-reference) runs a peer on each device. Its [protocol](protocol.md) explains the signed records and signaling. Its [browser smoke test](../scripts/browser-smoke.cjs) checks for a picture and audio. The [native Rust engine](https://github.com/TylerPetri/p2p-networking-project/tree/main/vhp1) explores a separate networking problem with small native messages on loopback. Lantern's browser video does not depend on either native protocol.

The Lantern product source, credentials, deployment configuration and binaries stay private.
