# Google Meet Milestones for ChromiumGo

The north-star goal in `README.md` is **joining a live Google Meet call inside ChromiumGo** (`CGO_ENABLED=0`, pure Go). This document breaks that goal into ten concrete, independently verifiable milestones (**GM1–GM10**) and tracks live progress measured by `cmd/meetprobe`.

## Summary Tracker

| Milestone | Scope | Status | Verification |
|---|---|---|---|
| **GM1** | JS Runtime + DOM/BOM Prelude wired into `content.Page` | **DONE** | `go test ./v8/js/... ./content/...` |
| **GM2** | Google Meet Bootstrap & Closure/Wiz Execution (past `Error("Ea")`) | **DONE** | `go run ./cmd/meetprobe` — 43 scripts run, 0 warnings, 0 JS errors |
| **GM3** | Modern CSS Layout for Meet UI (`var()`, `flex`, `border-box`, `position`, `opacity`) | **DONE** | `go test ./blink/css/... ./blink/layout/...` + Meet layout 1280×720 px |
| **GM4** | Interactive Forms, Buttons, Focus & Event Dispatch (Pre-Join Lobby) | **DONE** | Focus/blur/keydown/keyup/input/submit events, password masking, checkboxes, Tab cycling, caret/focus ring, macOS `Cmd+V` paste |
| **GM5** | Persistent Cookies, CORS, POST/XHR & WebSocket Signaling | **DONE** | `Fetcher.Do`, RFC 6265 SQLite `CookieJar`, origin `localStorage`, live `ActivePosted`/timer pump, pure-Go RFC 6455 `net/ws` + JS `WebSocket` (`TestJSWebSocketEndToEnd` passes) |
| **GM6** | JS-to-Wasm Bridge (`WebAssembly.instantiate`, imports, shared `Memory`, `f32`/`f64`/`i64`, `Table`/`Global`) via `wazero` | **DONE** | `v8/js/wasm.go` + `30_bom.js`; `TestGM6WasmImportsSharedMemoryAndFloatTypes` passes |
| **GM7** | Media Capture (`media/capture` + `navigator.mediaDevices.getUserMedia` / `enumerateDevices` + `<video>.srcObject`) | **DONE** | Pure-Go synthetic 30 FPS color-bars video & 48 kHz PCM audio tracks wired to `<video>` replaced rendering (`TestGM7GetUserMediaAndVideoSelfViewRender` passes) |
| **GM8** | WebRTC Stack (`RTCPeerConnection`, ICE/DTLS/SRTP, DataChannel) via `pion/webrtc/v4` | **DONE** | Pure-Go `media/webrtc` (`CGO_ENABLED=0`) bridged to JS `RTCPeerConnection` & `RTCDataChannel`; `TestGM8JSWebRTCPeerConnectionAndDataChannel` passes |
| **GM9** | Media Playback (`media/playback`: pure-Go VP8 decode, `VideoSink`, 48 kHz `AudioMixer`, Web Audio `AudioContext`/`AudioBuffer`) | **DONE (core)** | `golang.org/x/image/vp8` decode + `<video>` rendering + `AudioMixer` (`TestVP8DecodeVideoSinkAndAudioMixer` passes); OS audio sink & Opus decode follow-up |
| **GM10** | End-to-End Google Meet Session Verification | Next | Join real Meet room, two-way A/V, mute/cam/chat, leave cleanly |

---

## Completed Milestones

### GM1 — Live JS Runtime & BOM Integration (`DONE`)
- Wired `v8/js` (`modernc.org/quickjs`, ES2023) into `content.Page` (`content/js.go`, `content/render.go`).
- Added `v8/js/prelude/30_bom.js`: `Window` as `EventTarget`, `URL`/`URLSearchParams`, `location`, `history`, `navigator` (with `userAgentData`, `mediaDevices`, `permissions`, `locks`), `screen`, `localStorage`/`sessionStorage`, `fetch`/`Headers`/`Request`/`Response`/`XMLHttpRequest`, `Blob`/`File`/`FormData`, `CSS`/`getComputedStyle`/`matchMedia`, `ResizeObserver`/`IntersectionObserver`/`PerformanceObserver`, `MessageChannel`/`BroadcastChannel`, `crypto`, `trustedTypes`, `CanvasRenderingContext2D`, and spec-shaped `WebSocket`/`RTCPeerConnection`/`MediaStream`/`AudioContext` foundations.
- Added `--no-js` and `--settle` flags to `cmd/chromiumgo render` and unit tests in `v8/js/js_test.go` and `content/render_test.go`.

### GM2 — Google Meet Bootstrap & Closure/Wiz Execution (`DONE`)
- Previously (`tools/jsbench/README.md`), Meet's real bundle threw `Error("Ea")` during `initialize()` because `document.currentScript` and `#base-js` were missing.
- Implemented `document.currentScript` lifecycle tracking, dynamic `<script>` and `<style>` injection via `__host`, and fixed a `modernc.org/quickjs` `TypeError: circular reference` bug when discarding circular script completion values (`Runtime.Eval`).
- Verified against live `https://meet.google.com/abc-defg-hij` via `CGO_ENABLED=0 go run ./cmd/meetprobe`:
  - **31–43 scripts executed** (inline data callbacks, `base-js` ~1.4 MB bundle, and dynamically loaded Closure chunks)
  - **3–5 stylesheets** loaded
  - **`WIZ_global_data`**, **`AF_initDataCallback`**, **`#base-js`**, **`trustedTypes`**, **`RTCPeerConnection`**, **`mediaDevices`**, **`AudioContext`**, and **`WebAssembly`** all present
  - **0 warnings, 0 JS errors**
  - Pre-join lobby DOM populated (`"Enter your name to join"`, `"Ask to join"`, `"Ask to use Companion mode"`, 6 buttons, 1 input).

### GM3 — Modern CSS Layout for Meet UI (`DONE`)
- Added CSS custom properties (`--*`) and recursive `var(--name, fallback)` resolution in `blink/css/parse.go` and `blink/css/compute.go`.
- Added Blink-style `css.RuleSet` indexing (by ID, class, tag, universal) and cached parsed rules across DOM mutations in `content.Page`.
- Added `box-sizing: border-box`, `min/max-width`, `min/max-height`, `position` (`static`, `relative`, `absolute`, `fixed` + `top`/`right`/`bottom`/`left`), `opacity`, and full `display: flex` / `inline-flex` layout (`flex-direction`, `justify-content`, `align-items`, `flex-grow`, `gap`) in `blink/css`, `blink/layout`, and `blink/paint`.
- Added UA defaults for `c-wiz`, `c-data`, `noscript`, `button`, `input`, `textarea` in `blink/css/ua.go`.
- Verified with `TestFlexBorderBoxVarsAndPosition` and live `meetprobe` (rendered document expanded from collapsed `1280×18` to full-viewport `1280×720 px`).

### GM6 (Foundation) — JS-to-Wasm Bridge via `wazero` (`IN PROGRESS`)
- Added `v8/js/wasm.go` + `WebAssembly` JS global in `30_bom.js` (`validate`, `compile`, `instantiate`, `instantiateStreaming`, `Module`, `Instance`, `Memory`) backed by `wazero`.
- Verified with `TestWebAssemblyJSBridge` executing a real Wasm module from JS (`add(19, 23) === 42`) and `hasWebAssembly: true` in `meetprobe`.
- **Remaining for GM6 completion:** Pass JS `importObject` functions into `wazero` host modules and share linear `WebAssembly.Memory` buffers between QuickJS `Uint8Array` views and `wazero` so Meet's `loadAudioEncoder`, `loadNetEqWrapper`, and `loadAudioAnalyzer` Wasm modules execute.

---

## Remaining Milestones to Live Google Meet Session

### GM4 — Interactive Forms, Buttons, Focus & Event Dispatch (Pre-Join Lobby)
- **Goal:** User can type a guest name into Meet's `<input>`, click mic/camera toggles, and click "Ask to join" inside `cmd/chromiumgo-shell` (and headless tests).
- **Work:**
  1. Render `<input>` value/placeholder text, caret/focus ring, and `<button>` labels in `blink/layout` + `blink/paint`; add basic `<svg>` bounding-box/path rendering for Material icons.
  2. Wire mouse click, hover, focus/blur, and keyboard events from `browser/browser.go` into `content.Page.Runtime` (`MouseEvent`, `PointerEvent`, `KeyboardEvent`, `InputEvent`), triggering relayout & repaint when DOM changes.
  3. Wire `browser` interactive loop to `Runtime.Tick()` and `Runtime.Posted()` for async timers and `requestAnimationFrame`.
- **Exit Criterion:** Headless test loads Meet lobby, types `"Test User"`, clicks `"Ask to join"`, and observes Meet's join RPC attempt.

### GM5 — Authenticated Networking: Cookies, CORS, POST/XHR & WebSocket
- **Goal:** Support full bidirectional signaling and Google account authentication.
- **Work:**
  1. Persist HTTP cookies per origin/path/SameSite/HttpOnly in `store` (`chromiumgo.db`) and attach them in `net/fetch` and `document.cookie`.
  2. Support `POST`/`PUT`/`DELETE`/custom request headers/bodies in `net/fetch` and JS `fetch`/`XMLHttpRequest` (including `arrayBuffer()` / binary protobuf bodies used by Meet's `batchexecute` & `sync` RPCs).
  3. Implement real `WebSocket` (`wss://`) in Go (`net/ws`) bridged to `v8/js`'s `WebSocket` class for Meet signaling channels.
  4. Support Google OAuth / Sign-in flow (or cookie import into profile store) so authenticated Meet rooms load without guest-only restrictions.
- **Exit Criterion:** ChromiumGo exchanges Meet `batchexecute` RPCs and maintains a live signaling channel.

### GM6 (Full) — Meet Audio WebAssembly Modules (`loadAudioEncoder` / `NetEq`)
- **Work:** Expose `wazero` module memory as a JS `ArrayBuffer`/`Uint8Array` view and bridge JS `importObject` callbacks to `wazero` host functions; support `WebAssembly.Table` and `f32`/`f64`/`i64` params.
- **Exit Criterion:** Meet's audio processing Wasm modules instantiate and process PCM audio buffers in `wazero` with zero JS/Wasm link errors.

### GM7 — Media Devices & Capture (`getUserMedia`)
- **Goal:** Provide live audio and video tracks to Meet.
- **Work:**
  1. Implement `media/capture` with a deterministic synthetic video generator (color bars + moving timestamp) and 48 kHz sine/silence PCM audio source for CI/headless verification.
  2. Add Linux native capture backends (V4L2 webcam + PipeWire/PulseAudio microphone) behind pure-Go or build-tagged drivers.
  3. Connect `navigator.mediaDevices.getUserMedia` / `enumerateDevices` in `v8/js` to real `MediaStreamTrack` handles backed by `media/capture`.
- **Exit Criterion:** Meet's self-view preview renders live frames from ChromiumGo's virtual or real camera.

### GM8 — Pure-Go WebRTC Stack (`pion/webrtc`)
- **Goal:** Establish real ICE/DTLS/SRTP peer connections with Google Meet's SFU.
- **Work:**
  1. Add pure-Go `github.com/pion/webrtc/v4` (`CGO_ENABLED=0` compatible!) in a new `media/webrtc` package.
  2. Bridge `RTCPeerConnection` (`createOffer`, `createAnswer`, `setLocalDescription`, `setRemoteDescription`, `addIceCandidate`, `addTrack`, `addTransceiver`, `createDataChannel`, `getStats`, ICE/track events) in `v8/js` to `pion/webrtc`.
  3. Support Meet's Unified Plan SDP, Simulcast/RTX, RTCP feedback, and SCTP data channels.
- **Exit Criterion:** `RTCPeerConnection.connectionState` reaches `"connected"` with a real Meet SFU and exchanges SRTP packets.

### GM9 — Media Playback (`<video>`, `<audio>`, Codecs & Web Audio)
- **Goal:** Decode and render remote participants' video and play their audio.
- **Work:**
  1. Pure-Go VP8 (`golang.org/x/image/vp8`) and Opus decoder pipeline for incoming RTP tracks from `pion/webrtc`.
  2. Attach decoded video frames to `<video>` `HTMLVideoElement.srcObject` as replaced `image.NRGBA` bitmaps painted by `blink/paint` at 30 FPS (via dirty-rect / rAF cadence).
  3. Output decoded PCM audio via `AudioContext` / Linux audio sink.
- **Exit Criterion:** Remote participant video renders visibly inside a `<video>` tile and audio plays without underruns.

### GM10 — End-to-End Google Meet Session Verification
- **Goal:** Complete, reproducible call inside `cmd/chromiumgo-shell`.
- **Exit Criterion:** Open a live Meet URL, join the call, send & receive video + audio for ≥60 seconds, toggle mic/camera, send a chat message, and click Leave cleanly with `CGO_ENABLED=0`.

---

## Running the Live Meet Probe

```bash
CGO_ENABLED=0 go run ./cmd/meetprobe
CGO_ENABLED=0 go run ./cmd/meetprobe --url https://meet.google.com/abc-defg-hij --settle 500ms
```
