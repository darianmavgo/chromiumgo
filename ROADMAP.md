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

## M9 Interactive shell — not started

No window, URL bar, scrolling, or session history. The headless `render` / `config` CLI is the shell for milestones 1–8 so the default build stays CGO-free and does not need a display. An interactive UI should stay optional (build tag or a separate command) so headless CI does not grow a GUI dependency. GoFar's Gio window is tied to godeep's kernel and is not reused here.

## M10 JavaScript & DOM APIs, events, conformance — not started

No JavaScript execution, no DOM events, no WPT (or Acid2) harness. The engine is [modernc.org/quickjs](https://pkg.go.dev/modernc.org/quickjs) (pure Go, ES2023), chosen by `tools/jsbench` against goja and QuickJS-on-wazero using Google Meet's real bundle. GoFar's engine README describes a CSS 2.1 reftest plan against web-platform-tests, but that engine cannot paint yet and has not run the suite. A conformance subset belongs here after the layout subset is wide enough to make failures meaningful.
