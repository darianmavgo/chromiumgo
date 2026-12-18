# Handoff: M10 (JavaScript, DOM, conformance)

Work in progress. M9 is done (ROADMAP.md). Delete this file when M10 is done.

## Done so far (builds, existing tests pass, no new tests yet)

- `blink/dom`: comments, doctypes, fragments, `<template>` content, `Owner`, ordered attributes; `mutate.go` (validated insert/replace/remove/clone/adopt, `dom.Error` = DOMException name); `serialize.go` (inner/outerHTML); `ParseFragment`; `ParseNoScript`.
- `blink/css/selector.go`, `match.go`: attributes, `+`, `~`, structural pseudo-classes, `:not/:is/:where`, escapes. `ParseSelectors` is strict (querySelector); stylesheets stay lenient. `css.Inline` and `css.SplitDecls` are for `element.style`.
- `go.mod`: goja and xgb are pinned but not imported yet. goja is dropped: the JS engine is modernc.org/quickjs (`tools/jsbench/README.md`), which needs Go 1.25+, so bump `go.mod` and CI from 1.22.

## Constraints

- `CGO_ENABLED=0` everywhere. The headless `cmd/chromiumgo` must not import GUI code.
- Keep existing tests passing, and a page without JS must render as before.

## Plan

1. ~~**skia/paint**~~ done 2026-12-17 (viewport paint, image clipping, hit testing, `layout.Box.HitTest`; comments and `noscript` are still open): paint only the viewport by giving the destination NRGBA a `Rect` offset to the scroll position. `fillPixels` and `DrawImage` index `Pix` as if `Min` were 0, and `DrawImage` clips before scaling (squashes partly visible images); fix both. Add a source `Node` to `layout.Run`, hit testing, and element rects. Comments must not affect layout. Hide `noscript` in the UA sheet only when scripting is on.
2. **v8/js** (modernc.org/quickjs, chosen over goja by `tools/jsbench`: 4.8× faster, ES2023; limit run time with `VM.SetEvalTimeout`/`Interrupt`): an event loop usable without JS (timers, rAF, off-thread completions, a clock that can skip ahead for headless runs), and a JS prelude of DOM classes over Go host functions. Nodes map to one JS object each; never expose `*dom.Node` to scripts. Cover EventTarget/Event (capture, bubble, once, passive, `on*` handlers), Node/Element/Document, live collections, classList, dataset, style, getComputedStyle, geometry, canvas 2D fill/clear, history, location, storage, fetch, console. Limit script run time and call stack size.
3. **content.Page**: the live document. Scripts run in document order, then DOMContentLoaded, subresources, load. Mutations mark layout dirty. Relayout fetches new images asynchronously. `Render` becomes load, settle on virtual time, paint. Add `--no-js` and a settle-time flag.
4. ~~**browser**~~ done 2026-12-17, except pushState/popstate, which wait for JS: toolbar, URL field, scrolling, link clicks, session history including pushState/popstate, reload, error page. Loads run on a goroutine; the Page is owned by one goroutine at a time.
5. ~~**ui/x11 + cmd/chromiumgo-shell**~~ done 2026-12-17, checked by hand on XWayland: xgb window. Needs a display to check by hand; CI only builds it. If there is no display, say it is unverified.
6. **Conformance**: vendor a small subset of web-platform-tests with its 3-Clause BSD license and the source revision (166314ec6270b2491c7025487041624a75eaa672 was the one examined): `resources/testharness.js`, files from `dom/nodes`, `dom/events`, and CSS2 reftests. Serve with httptest, report through `testharnessreport.js`, and check results against a recorded expectations file so regressions and unexpected passes both fail. Do not edit the vendored tests or hide failures.
7. Tests for each package, an interactive example page, CI, then README, ARCHITECTURE, and ROADMAP with honest limits.

## Security rules

- An `http(s)` page may not navigate to, or load, `file:` URLs.
- JS `fetch` is same-origin only, denied on `file:` pages, refuses cross-origin redirects, and bypasses the HTTP cache (which stores post-redirect bodies under the requested URL).
- localStorage is per origin, size-capped, and lives in the profile `store`.
