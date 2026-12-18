# ADR: Curated Modern-Only Web Subset for ChromiumGo

- **Status:** Accepted
- **Date:** 2026-12-18

## Context

ChromiumGo targets a pure-Go (`CGO_ENABLED=0`) browser engine capable of rendering modern websites (e.g., Astro/Tailwind/Next.js portfolios, docs, web apps) and running real-time modern web applications like Google Meet (milestones GM1–GM10), while tracking performance against Google Chrome via our published benchmark feedback loop (`docs/benchmarks-progress.md`).

Full historical browser compatibility (quirks mode, floats & clearance, vertical margin collapsing, legacy HTML table layout algorithms, obsolete presentational tags, IE-era vendor layout engines) accounts for a disproportionate share of complexity in Blink/Gecko and prevents simple, fast invariants in style and layout.

## Decision

ChromiumGo explicitly adopts a **curated modern-only web subset**:

### Permanently Forfeited (Out of Scope)
- Quirks mode and almost-standards mode (`<!DOCTYPE>` layout switching)
- CSS floats (`float`, `clear`) and global float exclusion zones
- Vertical margin collapsing across sibling/parent boundaries
- Legacy HTML table auto-layout quirks (`table-layout: auto` cell negotiation, `<frameset>`, `<marquee>`, `<font>`, `<center>`)
- Legacy vendor layout engines (`-moz-box`, IE `filter`, legacy `-webkit-box` horizontal flex — keeping only 1-line pragmatic shims like `-webkit-box` → `block` for modern `-webkit-line-clamp`)
- Parser re-entrant `document.write()`, synchronous XHR, legacy `MutationEvent`, AppCache, WebSQL

### Kept (Core Modern Platform)
- Fault-tolerant HTML5 parsing (`golang.org/x/net/html`)
- Modern CSS cascade: specificity, `!important`, `--*` custom properties, `var()`, `rem`/`vw`/`vh`, `clamp()`/`min()`/`max()`, `box-sizing: border-box`, Flexbox, CSS Grid (`repeat(auto-fill|auto-fit, minmax(...))`), `position` (`static`/`relative`/`absolute`/`fixed`), `aspect-ratio`, `object-fit: cover`, `border-radius`, `overflow: hidden`, `radial-gradient()`
- Modern JS & Web Platform: ES2023 (`modernc.org/quickjs`), WebAssembly (`wazero`), DOM Events, Fetch/WebSocket, MediaDevices, WebRTC (`pion/webrtc`), `<video>`/`<audio>`

### Performance Invariants Exploited
Because floats, quirks mode, and margin collapsing are absent:
1. **Pre-parsed typed CSS declarations + stack-allocated `[propCount]winner` / `uint64` bitmask cascade** (`blink/css/propid.go`, `blink/css/compute.go`) — eliminates per-element `map[string]winner` allocations and repeated string parsing.
2. **Ancestor-exact `canonID` style sharing** (`blink/css/compute.go`) — identical sibling/repeated-card subtrees reuse computed `*css.Style` in O(1) whenever no positional selectors (`+`, `~`, `:nth-*`, `:first-child`, `:last-child`) are present.
3. **Zero-allocation class matching & lazy DOM query index** (`blink/dom/dom.go`, `blink/css/match.go`, `v8/js/dom.go`) — O(1) `#id`, `.class`, and `tag` candidate narrowing for `getElementById` / `querySelector` / `querySelectorAll`.
4. **Per-layout intrinsic width memoization + zero-alloc word slicing** (`blink/layout/layout.go`) and **scanline `copy()` opaque fills** (`skia/draw.go`).
5. **High-frequency input coalescing** (`mac-app/Sources/ChromiumGoKit/BrowserStore.swift`) for 120Hz trackpad scrolling, mouse hover, and live window resizing.
