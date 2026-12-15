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
