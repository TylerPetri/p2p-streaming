# Streaming protocol v1

## Invites

An invite is `p2pstream://v1/<base64url>`, with unpadded base64url of a UTF-8 JSON object of at most 8192 encoded characters. It has `v: 1`, `kind: "network" | "stream"`, `network` (the SDK overlay ID), and `bootstrap` (an SDK v1 invitation). The embedded invitation must be valid under the SDK's time and endpoint rules and have the same network ID. The SDK authenticates the bootstrap's Noise and Ed25519 identities when joining. Private bootstrap address scopes are local client policy. Loopback bootstrap is a desktop test option.

A stream invite additionally requires `creator` (the 64-character lowercase Ed25519 signing ID) and `stream` (32 lowercase hex characters from 16 random bytes). A link grants discovery. The viewer only accepts live records signed by its pinned creator for that exact stream. Only the creator role can start a broadcast, and it consumes network invites. A browser that loads the Mac loopback UI has the viewer role. The invite is public and transferable, and its outer wrapper has no issuer signature. An open network allows other identities to announce their own streams. Use a trusted sharing channel when selecting a stream or accepting bootstrap hints.

## Announcements and signaling

The application namespace is `p2p-streaming`, and messages use the topic `streaming-v1`. The SDK signs the application payload in its authenticated gossip envelope. Application authorization and deduplication use its verified Ed25519 `SigningKey`. Each record includes numeric `v: 1`, `network`, `kind`, and millisecond Unix `at`. Cross-network records, unknown fields, timestamps more than 3 seconds ahead of the receiving clock, and records at least 15 seconds old are rejected. Synchronize endpoint clocks. Nodes publish snapshots every 3 seconds and on peer connection. Newer timestamps replace older state per signer and kind.

| Kind | Fields and semantics |
| --- | --- |
| `presence` | `name` is an untrusted display label. The signing ID is the stable identity. |
| `live` | `stream` identifies a broadcast owned by the signer. Empty clears it. Starting again creates a fresh ID. |
| `watching` | `to` identifies the creator and `stream` identifies the broadcast. Empty values withdraw the watch. |
| `offer`, `answer`, `bye` | `to` is the recipient signing ID. `call` is a random 16-byte hex ID, `stream` is the broadcast, and `sdp` carries the bounded complete session description for offer and answer. |

Viewer estimates count unique signers with a fresh watching announcement for the creator and stream. Playback starts the watch lease. Pause and Leave withdraw it, and stale records expire after interruption. If the browser stops polling its local process, the local heartbeat stops advertising its previous stream or watch after about 10 seconds. Estimates are best effort. Open-network identities can misreport watching.

The viewer offers receive-only audio and video. The creator checks the stream ID and accepts one call at a time. The viewer accepts an answer only from the targeted signing identity for that call and stream. The signed SDP carries the WebRTC DTLS fingerprint. Media travels directly over ICE and DTLS-SRTP between browsers. SDK peers may see the signed signaling content (including network candidate metadata). They cannot modify that content under the sender's signing identity. Keep the network within the intended trust group. There is no TURN configuration.

## Engine pin and release boundaries

Import: `github.com/TylerPetri/p2p-networking-project/engine`

Resolved module: `github.com/TylerPetri/p2p-networking-project v0.0.0-20261206060503-3af35e723bbe` (commit `3af35e723bbeb9ed895d5eff2f5ad835caba1124`). Module content and metadata checksums are in `go.sum`.

- **Reachability.** The baseline SDK uses TCP for engine sessions. It does not automatically traverse NAT or provide an opaque relay circuit. Initial join needs one reachable bootstrap peer. Test Android and Mac reachability on the intended networks.
- **Signaling.** SDK `Send` requires a direct engine session, so this app uses signer-authenticated, logically addressed `Publish` for signaling. It is best-effort and visible to overlay relays. Missed signaling can require a retry. Reliable, confidential peer signaling across routed peers would be a generic SDK feature or a separately reviewed application protocol.
- **Mobile packaging.** This app uses a small gomobile binding. The SDK baseline does not itself qualify Android capture, lifecycle, or carrier networks. The WebView owns capture and WebRTC; the app owns the stream directory and call lifecycle.
- **Permission to distribute.** The pinned SDK's [Proprietary Evaluation Permission](https://github.com/TylerPetri/p2p-networking-project/blob/3af35e723bbeb9ed895d5eff2f5ad835caba1124/LICENSE.txt) limits use to evaluation. Obtain appropriate permission before distributing linked binaries or deploying for production.
