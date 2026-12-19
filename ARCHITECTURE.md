# Architecture

chromiumgo follows Chromium's split between the network stack, the renderer (Blink), the rasterizer (Skia), and the script engine (V8), in miniature and in pure Go. Packages can be replaced later without rewriting the whole pipeline.

```
URL → net/fetch (+ net/cache) → content
        → blink/dom → blink/css → v8/wasm (canvas bitmaps)
        → blink/layout → blink/paint → skia → PNG
profile: store (settings, files) + net/cache, one SQLite file
```

## Package map

| Package | Chromium counterpart | Role in this milestone |
|---|---|---|
| `cmd/chromiumgo` | `content/shell`, `chrome` (headless only) | `render` and `config` |
| `content` | `content/` | Fetch subresources, run wasm, drive style, layout, paint |
| `net/fetch` | `net/url_request`, URLLoader | GET `http`, `https`, and `file` |
| `net/cache` | `net/http/http_cache` | Disk cache keyed by URL |
| `store` | PrefService + a file store in the profile | Settings and named blobs |
| `blink/dom` | `blink/renderer/core/dom` | Tree built with `golang.org/x/net/html` |
| `blink/css` | Blink CSS parser + style resolver | Subset parser, cascade, computed style |
| `blink/layout` | Blink layout (block + inline) | Box tree |
| `blink/paint` | Blink paint | Walks boxes into raster ops |
| `skia` | `third_party/skia` (software) | Fonts, image decode, pixel fills |
| `v8/wasm` | V8 Wasm + Blink canvas bindings | wazero. JS is not in this package yet |
| `browser` | `chrome/browser/` | Multi-tab session, omnibox, history, bookmarks, input hit-testing |
| `ui/markup` | Declarative UI emitter | Emits WPF XAML (Win11) and SwiftUI markup (macOS) from `browser.StateSnapshot` |
| `ipc/hostipc` | GoDeep binary protobuf IPC | 9-byte multiplexed framing (`[len][streamID][kind][proto3]`) + `hostipc.proto` (`ui.view`, `frame.subscribe`, `ui.input`, `input.*`) |
| `ipc/uilink` | Legacy JSON UILink transport | Framed JSON IPC over `AF_UNIX` `socketpair` (macOS) or `stdin`/`stdout` pipes (`chromiumgo-uictl`) |
| `ipc/host` | Legacy JSON host service | Serves `mac-app` and `chromiumgo-uictl` over JSON UILink |
| `windows-app` | Thin Windows 11 WPF host | Speaks binary protobuf `hostipc` (`--hostipc-stdio`), loads streamed XAML via `XamlReader.Parse`, blits RGBA frames |
| `mac-app` | macOS SwiftUI/AppKit host | Native macOS window, Retina RGBA viewport, DevTools, and SwiftUI chrome |

## Native UI Architecture (GoDeep Protobuf `hostipc` + Go-Driven XAML & SwiftUI)

ChromiumGo adopts [GoDeep](https://github.com/darianmavgo/godeep)'s **binary protobuf `hostipc` + server-driven native markup** architecture (`godeep/pkg/hostipc` + `godeep/pkg/uiview`). Rather than duplicating browser logic in C# and Swift, **Go owns all state, rendering, and UI structure**, while each OS provides a thin native host that renders the streamed markup and blits pixels.

```
┌──────────────────────────────────────────────────────────────────────┐
│ Go Engine Process (chromiumgo-engine, CGO_ENABLED=0)                 │
│   blink + skia + v8/js + v8/wasm + net + store + browser.Session     │
│   ui/markup.RenderXAML(state)     ──▶ WPF XAML  (Windows 11)         │
│   ui/markup.RenderSwiftUI(state)  ──▶ SwiftUI   (macOS)              │
│   ipc/hostipc.Service (hostipc.proto):                               │
│     • Stream "ui.view"         ──▶ FrameData(UIViewFrame{markup})    │
│     • Stream "frame.subscribe" ──▶ FrameData(FrameNotice{path,w,h})  │
│     • RPC    "ui.input", "input.click/hover/scroll", "viewport.resize"│
└───────────────────────────────▲──────────────────────────────────────┘
                                │ GoDeep hostipc (Binary Protobuf, 9-byte header)
                                │ [uint32be Length][uint32be StreamID][uint8 Kind][Proto3]
                                │ Kind: 1=Request, 2=Response, 3=Data, 5=Cancel, 6=Close
           ┌────────────────────┴────────────────────┐
           ▼                                         ▼
┌─────────────────────────────┐           ┌─────────────────────────────┐
│ Windows 11 Host             │           │ macOS Host                  │
│ windows-app/Program.cs      │           │ mac-app/Sources/            │
│ (Thin WPF XAML shell)       │           │ (SwiftUI + AppKit shell)    │
│ • --hostipc-stdio (proto3)  │           │ • --ui-fd 3 (AF_UNIX pair)  │
│ • XamlReader.Parse(markup)  │           │ • CGImage Retina RGBA blit  │
│ • WriteableBitmap RGBA blit │           │ • Converging to hostipc +   │
│ • Forwards clicks/keys/url  │           │   Go-emitted SwiftUI markup │
└─────────────────────────────┘           └─────────────────────────────┘
```

### Responsibility Split

| Layer | Where | Responsible for | NOT responsible for |
|---|---|---|---|
| **Go code** | `cmd/chromiumgo-engine`, `browser/`, `ui/markup/`, `ipc/hostipc/`, `blink/`, `skia/`, `v8/`, `net/`, `store/` | **Everything about the browser and its UI structure:** HTML/CSS/JS/Wasm execution, layout & RGBA rasterization, multi-tab state, omnibox resolution, history/bookmarks/SQLite profile, emitting declarative **XAML** (`RenderXAML`) and **SwiftUI** (`RenderSwiftUI`) markup, streaming `UIViewFrame` & `FrameNotice` over binary protobuf `hostipc`, and interpreting `ui.input` actions by element `x:Name`. | OS window creation, native widget drawing, platform event loops, CGO. |
| **Windows 11 code** | `windows-app/Program.cs`, `windows-app/build.ps1`, `tools/devloop.ps1` | **Thin WPF XAML host (`ChromiumGoUI.exe`):** compiles with built-in Windows `csc.exe` (zero external SDKs/NuGet), spawns `chromiumgo-engine.exe --hostipc-stdio`, speaks 9-byte multiplexed binary proto3 (`hostipc.proto`), opens `ui.view` + `frame.subscribe` streams, loads Go-emitted XAML with `XamlReader.Parse`, blits double-buffered RGBA frames into `WriteableBitmap` (`viewport_image`), and sends `ui.input` / `input.*` / `viewport.resize` protobuf requests. | Tab logic, URL parsing, navigation rules, layout, JSON parsing, or hardcoding browser chrome views. |
| **SwiftUI / macOS code** | `mac-app/Sources/` | **Native macOS host (`ChromiumGo.app`):** spawns `chromiumgo-engine --ui-fd 3` over an inherited `AF_UNIX` `socketpair`, renders native macOS window chrome & Retina `CGImage` viewport from double-buffered RGBA frames, and routes user actions/shortcuts to Go. *(Being converged toward `ipc/hostipc` binary protobuf + Go-emitted SwiftUI markup via `ui.view {"format":"swiftui"}`.)* | Engine logic, networking, DOM/JS/CSS, or profile storage. |

## Networking and cache

`fetch.Fetcher.Get` reads `file` URLs from disk and GETs `http`/`https` with a 30s client. The user agent is `chromiumgo/0.1 (pure Go)` unless the profile sets `user_agent`.

The cache key is the URL without fragment or userinfo (the same key GoFar uses, which follows Chromium's HTTP cache key minus network isolation). A fresh entry is returned without a network round trip. A stale entry is revalidated with `If-None-Match` / `If-Modified-Since`; a 304 keeps the body and refreshes freshness. `no-store` and `Vary: *` are not stored. `no-cache` is stored but always revalidated. Freshness is `max-age`, else `Expires - Date`, else 10% of the age since `Last-Modified`, minus `Age`. That policy is ported from `godeep/apps/gofar/httpcache.go`. If the network fails and the entry is not `must-revalidate`, the stale body is used.

Bodies are capped at 32 MiB. Entries larger than an eighth of the budget are not stored. Past `cache.max_bytes` (default 64 MiB) the least recently used rows are deleted. Redirects are followed by `net/http` and stored under the URL that was requested. `file:` subresources of an `http(s)` document are refused.

## Store

`store.Open` creates `settings(key, value)` and `files(name, data, updated)` in SQLite via `modernc.org/sqlite` (`CGO_ENABLED=0`). `net/cache` creates `http_cache` in the same `*sql.DB` (`Store.DB()`), so a profile is one file: `chromiumgo.db`.

Why this package exists: no importable `store` module was found for Darian (see the README). Domain-specific `store.go` files in other repos are not a settings/file API.

Known keys the shell reads: `viewport_width`, `user_agent`, `cache.max_bytes`.

## DOM

`blink/dom` keeps element, text, and document nodes (comments and the doctype are dropped). Attributes are lower-cased. The HTML5 tree from `golang.org/x/net/html` is the parser; we do not reimplement tokenization.

## CSS

Supported selectors: type, `.class`, `#id`, `*`, descendant, child (`>`), and comma lists. `:hover`, attributes, siblings, and pseudo-elements are skipped so one unsupported selector does not drop its siblings in a comma list.

Supported properties: `display` (`block`, `inline`, `inline-block`, `none`), `color`, `background` / `background-color` (a color, not images), `width`, `height`, `margin`, `padding`, `border` / `border-width` / side widths / `border-color`, `font-size`, `font-weight`, `font-style`, `font-family`, `text-align`, `line-height`, `white-space` (`normal`, `nowrap`, `pre`; `pre-wrap` is treated as `pre`).

Shorthands expand to longhands before the cascade. Origins are user-agent then author. `!important` and inline `style` participate. Specificity is `(inline or id count, classes, types)`. Inherited properties: color, font-size, weight, style, family, text-align, line-height, white-space. Font-size keywords follow the pixel table in GoFar's engine (`medium` is 16). Named colors are copied from `apps/gofar/engine/colors.go`.

`@media` keeps `screen`, `all`, and queries that are not print-only. Other at-rules are ignored. The user-agent sheet marks the usual sections as blocks, hides `head`/`script`/`style`, sets body margin to 8px, and colors links `#0000ee`.

Not in the cascade yet: `box-sizing` (content-box only), `position`, `float`, flex, grid, backgrounds images, `opacity`, text-decoration, generated content.

## Layout and paint

Block boxes stack in normal flow. Percentage and `em` resolve against the containing block's content width and the element's font size. Horizontal `margin: auto` centers a sized block. Vertical auto margins are zero. Adjacent margins do not collapse. A specified height is a minimum (overflow stays visible).

Inline layout word-wraps inside the content box, honors `text-align` (`left`, `center`, `right`; `justify` is left), and places replaced `img` / `canvas` atoms on the line when they are not `display: block`. `white-space: pre` keeps text and does not wrap. Mixed inline and block children get anonymous block boxes around the inline runs.

`img` and `canvas` use CSS size when set, otherwise the `width`/`height` attributes, otherwise the image's pixel size (canvas defaults 300×150). One axis set scales the other by the intrinsic ratio.

Paint fills backgrounds and borders, draws text with the Go font faces, and copies images. Equal-size NRGBA sources (the wasm canvas, the sample mark) are copied so those colors stay exact. Other sizes use bilinear `golang.org/x/image/draw`, which is what GoFar's renderer imports.

Fonts match `apps/gofar/engine/fonts.go`: the Go font family (regular, bold, italic, mono), `opentype.FaceOptions{Size: cssPx, DPI: 72, Hinting: None}`, rounded ascent and descent. Generic names (`serif`, `sans-serif`, `monospace`, `arial`, `times new roman`, …) map the same way. The page background is the root background, else the body's, else white — so a transparent `<html>` still shows the body color in the margin, as browsers do.

## WebAssembly

`v8/wasm` is wazero with a `canvas` host module (`fill_rect`, `clear`). `content` loads `<script type="application/wasm" src="…" data-canvas="id">`, allocates an NRGBA buffer at the canvas attribute size, calls `draw`, and hands that image to layout as the canvas's replaced content. A module that fails to instantiate fails the render. There is no WASI, no JS glue, and no WebGL.

The sample module's text form is `examples/hello/draw.wat`. `examples/hello/gen.go` (`go run gen.go`) writes that file and `draw.wasm` from one rectangle list so they do not drift.

## Raster packages (GoFar)

Standardized on the decoders GoFar's `engine/images.go` actually blank-imports, plus the font and draw packages that file's neighbors use:

- `image/png`, `image/jpeg`, `image/gif`
- `golang.org/x/image/bmp`
- `golang.org/x/image/webp`
- `golang.org/x/image/font`, `font/opentype`, `font/gofont/go*`
- `golang.org/x/image/draw`

`docs/os/gofar.md` in godeep lists many more formats (AVIF via wazero, TIFF, and so on). Those imports are not in `images.go`, so chromiumgo does not pretend to decode them.

## What is stubbed

- JavaScript, DOM events, and layout-dependent DOM APIs (milestone 10; [goja](https://github.com/dop251/goja) is the candidate, and GoFar already runs it for a smaller DOM)
- A window, URL bar, scrolling, and session history (milestone 9). The CLI stays headless so the default build needs no CGO and no GPU
- Floats, flex, grid, absolute/fixed positioning, margin collapsing, tables, form controls
- Selector pseudo-classes, attributes, and sibling combinators
- Background images, `box-sizing`, opacity, text-decoration, per-glyph font fallback, `@font-face`
- `white-space: pre-wrap` (treated as `pre`)
- Partitioned HTTP cache, service workers, and caching under the post-redirect URL
- WPT / Acid2. GoFar's engine README describes a reftest harness that has not been run because that engine cannot paint yet. A harness belongs with milestone 10, after the subset here is wider
