# Roadmap

Status of the ten milestones Darian asked to track. "Done" means the milestone's outcome works in this tree and is covered by `go test ./...` (and, for paint and wasm, by rendering `examples/hello`). It does not mean parity with Chromium.

## M1 Foundation — done

Repo layout mirrors Chromium's major pieces (`net`, `blink` dom/css/layout/paint, `skia`, `v8/wasm`, `content`, `cmd/chromiumgo`). `go.mod` is `github.com/darianmavgo/chromiumgo`. GitHub Actions runs `CGO_ENABLED=0 go build ./...` and `go test ./...`. This file, `README.md`, and `ARCHITECTURE.md` are the map and the notes that would otherwise have lived only in a pull request.

## M2 Networking & cache — done

`net/fetch` loads `http`, `https`, and `file`. `net/cache` is a SQLite HTTP cache keyed by URL, with ETag / Last-Modified revalidation, `max-age` / `Expires` / heuristic freshness, `no-store`, and LRU eviction. Freshness rules follow GoFar's `httpcache.go` (Chromium's private-cache behavior, reimplemented). A 304 keeps the stored body.

## M3 Config & storage — done

The `store` package holds string settings and named files in the same CGO-free SQLite database as the cache (`modernc.org/sqlite`).

No importable Go package named `store` exists in Darian's public GitHub accounts (`darianmavgo`, `darianhickman`). pkg.go.dev has no match. `github.com/darianmavgo/store` is not visible to the GitHub API. `store.go` files in `backtestgosqlite` and `trade_well` are domain stores, not a config/file library, so this repo has its own.

The shell reads `viewport_width`, `user_agent`, and `cache.max_bytes` from it.

## M4 HTML parsing & DOM — done

`blink/dom` turns HTML into an element/text tree with `golang.org/x/net/html` (the same parser GoFar's engine uses). Attributes, classes, ids, and parent links are available to style and layout.

## M5 CSS parsing, cascade, computed style — done

`blink/css` parses a useful subset (type/class/id/universal selectors, descendant and child combinators, the box and text properties listed in `ARCHITECTURE.md`), expands shorthands, and cascades user-agent, author, inline, and `!important` by specificity and order. Named colors match GoFar's table. Computed font-size is in pixels; percentages and `em` wait for layout.

Not started inside this milestone: the rest of CSS (flex, grid, variables, animations, the full selector grammar).

## M6 Layout: block, inline, text, box model — done

`blink/layout` builds block boxes and inline line boxes (word wrap, `text-align`, replaced images and canvases). The content box honors width, height (as a minimum), margin, padding, and border. Horizontal `margin: auto` centers a sized block.

Not in this pass: margin collapsing, floats, flex, grid, absolute positioning, tables.

## M7 Paint & raster — done

`blink/paint` plus `skia` write an NRGBA image; the CLI encodes PNG. Decoders are the ones `godeep/apps/gofar/engine/images.go` registers: PNG, JPEG, GIF, BMP (`golang.org/x/image/bmp`), and WebP (`golang.org/x/image/webp`). Text uses Go fonts through `golang.org/x/image/font` with the same face options as GoFar. Scaled images use `golang.org/x/image/draw`.

`chromiumgo render examples/hello/index.html -o out.png` produces a page of styled text, boxes, a PNG mark, and a wasm-painted canvas.

## M8 WebAssembly via wazero — done

`v8/wasm` loads a module referenced by `<script type="application/wasm" src data-canvas>`. Host functions `canvas.fill_rect` and `canvas.clear` draw into that canvas's bitmap, which layout paints as a replaced element. `examples/hello/draw.wat` is the source; `draw.wasm` is what the page runs (`go run gen.go` regenerates both).

## M9 Interactive shell — done (X11)

`cmd/chromiumgo-shell` opens an X11 window (pure Go through `jezek/xgb`, which works over XWayland). It has back, forward, reload/stop, a URL field (Ctrl+L, editing, Enter, Escape), link clicks with hit testing, same-document `#fragment` links, session history that keeps each entry's scroll position, wheel and keyboard scrolling, async loads that can be stopped, an error page, and HiDPI through a device scale factor (`--scale`, `$CHROMIUMGO_SCALE`, the `device_scale` setting). Only the visible part of the page is painted.

The state lives in `browser`, which has no display code and is tested headless (`browser_test.go`: history, links, fragments, URL editing, stop, resize, at scale 1 and 2). The window was checked by hand on 2026-12-17 on Hyprland/XWayland at scale 2, driven with synthetic X events and screenshots: typing a URL, clicking a link with a fragment, `#top`, the wheel, Alt+Left twice, then Alt+Right. `--shot out.png` renders one frame without a window.

Not yet: tabs, text selection, the clipboard (paste works through `Browser.Paste`, but nothing calls it), a pointer cursor over links, find in page, a Wayland-native or godeep window. Pages still lay out as they did in M6, so most real sites look wrong until flex, positioning and the rest of CSS arrive.

## M10 JavaScript & DOM APIs, events, conformance — done

`v8/js` ([modernc.org/quickjs](https://pkg.go.dev/modernc.org/quickjs), pure Go, ES2023 + `github.com/coregx/coregex` SIMD RegExp acceleration) is wired into `content.Page` with DOM/Event/BOM preludes (`00_base.js`, `10_events.js`, `20_dom.js`, `30_bom.js`), Canvas 2D command-buffer batching, and a full `wazero`-backed `WebAssembly` JS API (`v8/js/wasm.go`). `blink/css`, `blink/dom`, `blink/layout`, and `skia` include direct slab-allocated HTML parsing, Blink-style `RuleSet` indexing + incremental subtree style recalc, CSS custom properties (`var()`), `display: flex`/`grid`, `box-sizing: border-box`, `position`, `opacity`, `overflow: hidden` clipping, `:scope`, `@media`, and pure-Go SVG `<img>` decoding. WPT-style `testharness.js` conformance suites with recorded expectations run in `blink/wpt`.

## Google Meet Milestones (GM1–GM10)

Specific milestones for running a live Google Meet call inside ChromiumGo are tracked in [docs/MEET_MILESTONES.md](docs/MEET_MILESTONES.md) and probed live with `go run ./cmd/meetprobe`:

- **GM1** (JS runtime + DOM/BOM wired into `content.Page`): **done**
- **GM2** (Google Meet bootstrap past `Error("Ea")`; 31–43 live scripts executed, 0 JS errors): **done**
- **GM3** (Modern CSS: `var()`, `flex`, `border-box`, `position`, `opacity`, `@media`, `flex-shrink`, `overflow: hidden` clipping, `:scope`): **done**
- **GM4** (Interactive forms, buttons, focus/blur/submit, caret, paste): **done**
- **GM5** (HTTP POST/headers/Fetch Metadata, SQLite cookies/`localStorage`, live async JS pump, pure-Go RFC 6455 `net/ws` + JS `WebSocket`): **done**
- **GM6** (Full JS `WebAssembly` bridge via `wazero`: JS `importObject` callbacks, shared `WebAssembly.Memory`, `i32`/`i64`/`f32`/`f64`, `Table`/`Global`): **done**
- **GM7** (`media/capture` synthetic 30 FPS video & 48 kHz audio wired to `navigator.mediaDevices.getUserMedia` and `<video>.srcObject`): **done**
- **GM8** (Pure-Go `media/webrtc` via `pion/webrtc/v4` bridged to JS `RTCPeerConnection` & `RTCDataChannel`): **done**
- **GM9** (`media/playback`: pure-Go VP8 decode, `VideoSink`, `AudioMixer`, `AudioContext`/`AudioBuffer`): **done (core)**
- **GM10**: End-to-end live Google Meet call verification (next).

## Benchmarks & Experiments

- **Chrome Performance Feedback Loop:** [docs/benchmarks-progress.md](docs/benchmarks-progress.md) (`go run ./cmd/chromiumgo-bench --record`) — benchmarks mapped to Speedometer 3.1, JetStream 3.0, MotionMark 1.3, Dromaeo, and Blink `perf_tests`, run side-by-side against local Google Chrome with JSONL history and regression detection.
- **Experiment — 100-Node HTML Cursor Pagination:** [docs/experiment-html-pagination.md](docs/experiment-html-pagination.md) (`go run ./experiments/paginate/cmd/run`) — database-style `(ByteOffset, OpenTagStack)` cursor streaming only the first 100 nodes per page.
- **Experiment — Depth-5 & Attribute-5 Cap on Popular Sites:** [docs/experiment-depth-attr-cap5.md](docs/experiment-depth-attr-cap5.md) (`go run ./experiments/depthcap/cmd/run`) — empirical breakage study across live websites.
