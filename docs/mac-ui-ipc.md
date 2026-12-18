# Native macOS Browser Architecture & GoDeep UILink IPC

ChromiumGo splits the browser into two processes on macOS (`darwin`), adopting the **UILink** IPC paradigm from [github.com/darianmavgo/godeep](https://github.com/darianmavgo/godeep) (`docs/os/UILink.md` and `mac-app/`):

```
ChromiumGo.app (Native Swift 6 / SwiftUI + AppKit)      chromiumgo-engine (Pure Go, CGO_ENABLED=0)
  UILinkClient.launch()                                   --ui-fd 3 (inherited AF_UNIX socketpair)
    socketpair(AF_UNIX, SOCK_STREAM) ── fd 3 ───────────▶ ipc/uilink.OpenFD(3) -> ipc/uilink.Server
    POSIX_SPAWN_CLOEXEC_DEFAULT                           ipc/host.Service (single-owner goroutine)
    call("hello", {proto:1, name:"chromiumgo-mac"}) ────▶   browser.Session (multi-tab + Omnibox)
    call("tab.new" / "nav.go" / "omnibox.suggest" /         content + blink + skia + v8/js + v8/wasm
         "input.click" / "input.scroll" / "viewport.resize")
    ◀─────────────── event("state", BrowserState)         tabs, active tab, omnibox URL, hover, cursor
    ◀─────────────── event("frame", FrameNotice)          path to double-buffered raw RGBA8 viewport
    close(fd) ────── EOF ───────────────────────────────▶ clean shutdown + temp framebuffer cleanup
```

## Why GoDeep's UILink Paradigm Fits ChromiumGo

1. **Zero Ports, Zero Filesystem Socket Names:** `socketpair(AF_UNIX, SOCK_STREAM)` passed as inherited fd 3 (`POSIX_SPAWN_CLOEXEC_DEFAULT`) creates a private, full-duplex byte stream that no other local process can open.
2. **Automatic Lifetime Coupling:** The native macOS UI owns `chromiumgo-engine`'s lifetime. Closing the window or crashing closes the UI's end of the socketpair, delivering `EOF` to Go so the engine exits immediately and cleans up its temporary framebuffer directory.
3. **Pure Go (`CGO_ENABLED=0`) Engine:** The Go process needs zero AppKit/Objective-C/CGO bindings and cross-compiles cleanly for `GOOS=darwin GOARCH=arm64` and `GOOS=darwin GOARCH=amd64` from any host.
4. **Control Over Socket, Pixels Out-of-Band (UILink Rule 6):** Control calls and `state` notices use 4-byte big-endian length-prefixed JSON (`[uint32 BE len][JSON Msg]`, protocol v1). Rendered Retina page viewports (`image.NRGBA`) are written to an alternating double-buffered raw RGBA8 file pair (`$TMPDIR/chromiumgo-ui-<pid>/frame-{0,1}.rgba`) and announced via a ~120-byte `frame` notice so Swift maps the bytes directly into a `CGImage` (`CGImageAlphaInfo.last | .byteOrder32Big`) with zero PNG encoding overhead.
5. **Backpressure & Single Ownership:** One goroutine owns `browser.Session` (DOM, QuickJS, CSS, layout, paint), coalescing bursts of scroll/resize/load events and dropping stale notices if the UI lags.

## Browser Features Implemented

- **Multi-Tab Management (`browser/session.go`):** Independent per-tab session history, scroll offset, async load cancellation, background tabs (`⌘`-click / middle-click), `⌘T` new tab, `⌘W` close tab, `⌘1..9` & `⇧⌘[`/`⇧⌘]` tab switching, and automatic fresh New Tab when closing the last tab.
- **Omnibox (`browser/omnibox.go`):**
  - Resolves explicit URLs (`https://`, `http://`, `file://`, `chromiumgo://`), local paths, `localhost:port`, bare hostnames (`meet.google.com/abc-defg-hij` → `https://...`), and search queries (DuckDuckGo HTML by default, configurable via `search_engine` in SQLite `store`).
  - Live autocomplete (`omnibox.suggest`) combining direct URL/search actions, open tab switches, SQLite-persisted browsing history, and built-in pages (`chromiumgo://newtab`, `chromiumgo://history`, `chromiumgo://about`).
- **Native macOS Chrome (`mac-app/`):** Native SwiftUI tab strip with loading spinners, native Omnibox with keyboard-navigable autocomplete overlay, AppKit `NSView` Retina viewport with link hover status pill and dynamic cursor (`pointingHand`, `iBeam`, `arrow`), smooth trackpad scrolling, and standard macOS browser menu bar shortcuts.

## Building & Running on macOS (Darwin)

```bash
# Build ChromiumGo.app (Swift UI + bundled pure-Go chromiumgo-engine in Contents/Helpers/)
make macos

# Build and launch ChromiumGo.app
make macos-run

# Run Go IPC tests + Swift live-engine checks (macOS)
make macos-test

# Cross-compile the pure-Go macOS engine binaries from Linux or macOS
make darwin-engine
```

## Verification Notes

- Verified on Linux (`CGO_ENABLED=0`):
  - `go test -count=1 ./browser/... ./ipc/...` passes, including 10× socketpair stress tests, Go↔Swift schema parity (`ipc/host/swift_schema_test.go`), and spawning a real `chromiumgo-engine` child process over inherited fd 3.
  - `make darwin-engine` cross-compiles both `darwin/arm64` and `darwin/amd64` `chromiumgo-engine` binaries cleanly with `CGO_ENABLED=0`.
- **macOS Swift compile note:** Because this build environment is Linux (no macOS SDK / Swift toolchain), `mac-app/` Swift sources have been schema-checked against Go but must be compiled on a macOS 14+ host with `make macos` / `make macos-test`.
