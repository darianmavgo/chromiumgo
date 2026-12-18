# ChromiumGo vs Google Chrome — Performance Feedback Loop

Automated tracking of ChromiumGo against published web browser benchmarks and local Google Chrome executions on the same machine.

## 1. Published Web Browser Benchmarks

| Published Benchmark | Maintainer | Focus | Published Chrome Reference | ChromiumGo Harness Workload |
|---|---|---|---|---|
| [Speedometer 3.1](https://browserbench.org/Speedometer3.1/) | BrowserBench (Apple / Google / Mozilla) | Web app responsiveness: DOM mutations, style recalc, layout, paint, JS frameworks | 61.0 (MacBook Pro M5, Jun 2026); 19.4 (Win x64) / 55.3 (macOS ARM) Browserating Dec 2026 | `speedometer_todomvc` |
| [JetStream 3.0](https://browserbench.org/JetStream/) | BrowserBench (Apple / Google / Mozilla) | JavaScript & WebAssembly compute, parsing, RegExp, JSON, GC, classes | 469 (MacBook Pro M5, Jun 2026) | `jetstream_compute, jetstream_regexp_json` |
| [MotionMark 1.3](https://browserbench.org/MotionMark1.3/) | BrowserBench / WebKit Open Governance | Graphics pipeline & Canvas 2D / DOM rasterization throughput at 60 FPS | ~1800–3500+ (hardware-dependent, 900x600) | `motionmark_canvas` |
| [Dromaeo DOM Suite](https://en.wikipedia.org/wiki/List_of_web_browser_performance_tests) | Mozilla (classic DOM microbenchmark) | DOM querying (querySelectorAll, getElementsByClassName, getElementById) and traversal | Sub-millisecond per 100 selector queries in Blink | `dromaeo_dom_query` |
| [Blink perf_tests & DebugBear HTML Parser Throughput](https://www.debugbear.com/blog/html-parser-throughput) | Chromium Blink / DebugBear | HTML tokenization & DOM tree building (MB/s), CSS cascade, block/inline layout | ~50–150 MB/s HTML parse throughput in Blink | `blink_html_parse, blink_style_layout` |

## 2. Latest Run: ChromiumGo vs Google Chrome

- **Timestamp:** `2026-12-18T19:57:02Z`
- **Git SHA:** `e5332b9` (coregex-shared-dirty-style-svg-wpt)
- **Environment:** `darwin/arm64`, `go1.27.4`
- **Reference Browser:** `Google Chrome 159.0.8154.112`
- **Composite Chrome Parity Index (geometric mean):** **34.27%** (median **2.06x** slower than Chrome)

| Benchmark | Published Suite | Subsystem | ChromiumGo (ms) | Chrome (ms) | Slowdown Ratio | Chrome Parity | Check |
|---|---|---|---:|---:|---:|---:|---|
| `speedometer_todomvc` | Speedometer 3.1 | JS + DOM + CSS + Layout | 28.56 | 3.50 | 8.16x | 12.26% | PASS |
| `jetstream_compute` | JetStream 3.0 | JS Engine (QuickJS vs V8) | 56.90 | 10.50 | 5.42x | 18.45% | PASS |
| `jetstream_regexp_json` | JetStream 3.0 | JS Engine (JSON/RegExp) | 15.17 | 2.50 | 6.07x | 16.48% | PASS |
| `motionmark_canvas` | MotionMark 1.3 | Canvas 2D + Skia Raster | 1.05 | 0.50 | 2.09x | 47.80% | PASS |
| `dromaeo_dom_query` | Dromaeo DOM Suite | blink/dom + blink/css Selector Match | 0.06 | 0.60 | 0.10x | 100.00% | PASS |
| `blink_html_parse` | Blink perf_tests / DebugBear HTML Parse | blink/dom HTML Parser | 4.67 | 5.60 | 0.83x | 100.00% | PASS |
| `blink_style_layout` | Blink perf_tests Layout | blink/css + blink/layout + blink/paint | 0.96 | 0.30 | 3.21x | 31.18% | PASS |

## 3. Top Bottlenecks Ranked by Gap to Chrome

1. **`speedometer_todomvc`** (JS + DOM + CSS + Layout): **8.16x** slower than Chrome (28.56 ms vs 3.50 ms, parity 12.26%)
2. **`jetstream_regexp_json`** (JS Engine (JSON/RegExp)): **6.07x** slower than Chrome (15.17 ms vs 2.50 ms, parity 16.48%)
3. **`jetstream_compute`** (JS Engine (QuickJS vs V8)): **5.42x** slower than Chrome (56.90 ms vs 10.50 ms, parity 18.45%)
4. **`blink_style_layout`** (blink/css + blink/layout + blink/paint): **3.21x** slower than Chrome (0.96 ms vs 0.30 ms, parity 31.18%)
5. **`motionmark_canvas`** (Canvas 2D + Skia Raster): **2.09x** slower than Chrome (1.05 ms vs 0.50 ms, parity 47.80%)
6. **`blink_html_parse`** (blink/dom HTML Parser): **0.83x** slower than Chrome (4.67 ms vs 5.60 ms, parity 100.00%)
7. **`dromaeo_dom_query`** (blink/dom + blink/css Selector Match): **0.10x** slower than Chrome (0.06 ms vs 0.60 ms, parity 100.00%)

## 4. Feedback Loop History

| # | Timestamp | Git SHA | Label | Composite Parity | Composite Ratio | Speedometer (ms) | JetStream Compute (ms) | HTML Parse (ms) |
|---:|---|---|---|---:|---:|---:|---:|---:|
| 1 | 2026-12-18T14:13:16Z | `fd2e911` | baseline | 11.65% | 8.59x | 108.66 | 152.44 | 59.95 |
| 2 | 2026-12-18T14:16:21Z | `fd2e911` | css-ruleset-and-selector-cache | 13.09% | 7.64x | 109.61 | 145.69 | 56.11 |
| 3 | 2026-12-18T14:23:35Z | `fd2e911` | gm3-flex-vars-wasm-bridge | 10.77% | 9.29x | 116.96 | 160.18 | 59.73 |
| 4 | 2026-12-18T15:33:40Z | `0d02358` | grid-radius-cover-fast-paint | 11.17% | 8.95x | 113.94 | 145.89 | 58.46 |
| 5 | 2026-12-18T15:44:02Z | `1b1d1ca` | preparse-css-share-dom-idx-fast-fill | 17.22% | 5.81x | 119.11 | 148.50 | 65.20 |
| 6 | 2026-12-18T19:35:27Z | `358deca` |  | 0.00% | 0.00x | 37.29 | 58.20 | 20.94 |
| 7 | 2026-12-18T19:35:55Z | `358deca` | macos-baseline | 9.77% | 10.24x | 36.76 | 56.76 | 21.12 |
| 8 | 2026-12-18T19:40:55Z | `358deca` | canvas-batch-domgen-fastparse-wrapcache | 18.21% | 3.98x | 33.14 | 57.23 | 18.37 |
| 9 | 2026-12-18T19:42:35Z | `358deca` | paint-only-invalidation-tagwrap-fastcanvas | 23.92% | 3.15x | 32.20 | 57.07 | 10.68 |
| 10 | 2026-12-18T19:44:00Z | `358deca` | lazy-collection-native-classop | 30.62% | 2.31x | 29.07 | 56.80 | 4.36 |
| 11 | 2026-12-18T19:56:21Z | `e5332b9` | coregex-incremental-style-svg-wpt | 29.37% | 2.50x | 29.07 | 58.93 | 3.98 |
| 12 | 2026-12-18T19:57:02Z | `e5332b9` | coregex-shared-dirty-style-svg-wpt | 34.27% | 2.06x | 28.56 | 56.90 | 4.67 |

## 5. Running the Feedback Loop

```bash
# Run suite vs local Google Chrome, append to docs/data/benchmarks-history.jsonl, update docs/benchmarks-progress.md:
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --record --label "after optimization"

# Run CI regression check (fails if any benchmark regresses >15% vs last recorded run):
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --max-regression 15
```
