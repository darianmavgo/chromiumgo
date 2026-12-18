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

- **Timestamp:** `2026-12-18T15:44:02Z`
- **Git SHA:** `1b1d1ca` (preparse-css-share-dom-idx-fast-fill)
- **Environment:** `linux/amd64`, `go1.26.0`
- **Reference Browser:** `Google Chrome 158.0.8127.36`
- **Composite Chrome Parity Index (geometric mean):** **17.22%** (median **5.81x** slower than Chrome)

| Benchmark | Published Suite | Subsystem | ChromiumGo (ms) | Chrome (ms) | Slowdown Ratio | Chrome Parity | Check |
|---|---|---|---:|---:|---:|---:|---|
| `speedometer_todomvc` | Speedometer 3.1 | JS + DOM + CSS + Layout | 119.11 | 17.00 | 7.01x | 14.27% | PASS |
| `jetstream_compute` | JetStream 3.0 | JS Engine (QuickJS vs V8) | 148.50 | 36.00 | 4.12x | 24.24% | PASS |
| `jetstream_regexp_json` | JetStream 3.0 | JS Engine (JSON/RegExp) | 36.80 | 9.20 | 4.00x | 25.00% | PASS |
| `motionmark_canvas` | MotionMark 1.3 | Canvas 2D + Skia Raster | 19.80 | 1.20 | 16.50x | 6.06% | PASS |
| `dromaeo_dom_query` | Dromaeo DOM Suite | blink/dom + blink/css Selector Match | 20.15 | 1.50 | 13.44x | 7.44% | PASS |
| `blink_html_parse` | Blink perf_tests / DebugBear HTML Parse | blink/dom HTML Parser | 65.20 | 36.60 | 1.78x | 56.14% | PASS |
| `blink_style_layout` | Blink perf_tests Layout | blink/css + blink/layout + blink/paint | 25.85 | 5.30 | 4.88x | 20.50% | PASS |

## 3. Top Bottlenecks Ranked by Gap to Chrome

1. **`motionmark_canvas`** (Canvas 2D + Skia Raster): **16.50x** slower than Chrome (19.80 ms vs 1.20 ms, parity 6.06%)
2. **`dromaeo_dom_query`** (blink/dom + blink/css Selector Match): **13.44x** slower than Chrome (20.15 ms vs 1.50 ms, parity 7.44%)
3. **`speedometer_todomvc`** (JS + DOM + CSS + Layout): **7.01x** slower than Chrome (119.11 ms vs 17.00 ms, parity 14.27%)
4. **`blink_style_layout`** (blink/css + blink/layout + blink/paint): **4.88x** slower than Chrome (25.85 ms vs 5.30 ms, parity 20.50%)
5. **`jetstream_compute`** (JS Engine (QuickJS vs V8)): **4.12x** slower than Chrome (148.50 ms vs 36.00 ms, parity 24.24%)
6. **`jetstream_regexp_json`** (JS Engine (JSON/RegExp)): **4.00x** slower than Chrome (36.80 ms vs 9.20 ms, parity 25.00%)
7. **`blink_html_parse`** (blink/dom HTML Parser): **1.78x** slower than Chrome (65.20 ms vs 36.60 ms, parity 56.14%)

## 4. Feedback Loop History

| # | Timestamp | Git SHA | Label | Composite Parity | Composite Ratio | Speedometer (ms) | JetStream Compute (ms) | HTML Parse (ms) |
|---:|---|---|---|---:|---:|---:|---:|---:|
| 1 | 2026-12-18T14:13:16Z | `fd2e911` | baseline | 11.65% | 8.59x | 108.66 | 152.44 | 59.95 |
| 2 | 2026-12-18T14:16:21Z | `fd2e911` | css-ruleset-and-selector-cache | 13.09% | 7.64x | 109.61 | 145.69 | 56.11 |
| 3 | 2026-12-18T14:23:35Z | `fd2e911` | gm3-flex-vars-wasm-bridge | 10.77% | 9.29x | 116.96 | 160.18 | 59.73 |
| 4 | 2026-12-18T15:33:40Z | `0d02358` | grid-radius-cover-fast-paint | 11.17% | 8.95x | 113.94 | 145.89 | 58.46 |
| 5 | 2026-12-18T15:44:02Z | `1b1d1ca` | preparse-css-share-dom-idx-fast-fill | 17.22% | 5.81x | 119.11 | 148.50 | 65.20 |

## 5. Running the Feedback Loop

```bash
# Run suite vs local Google Chrome, append to docs/data/benchmarks-history.jsonl, update docs/benchmarks-progress.md:
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --record --label "after optimization"

# Run CI regression check (fails if any benchmark regresses >15% vs last recorded run):
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --max-regression 15
```
