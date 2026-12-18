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

- **Timestamp:** `2026-12-18T14:23:35Z`
- **Git SHA:** `fd2e911` (gm3-flex-vars-wasm-bridge)
- **Environment:** `linux/amd64`, `go1.26.0`
- **Reference Browser:** `Google Chrome 158.0.8127.36`
- **Composite Chrome Parity Index (geometric mean):** **10.77%** (median **9.29x** slower than Chrome)

| Benchmark | Published Suite | Subsystem | ChromiumGo (ms) | Chrome (ms) | Slowdown Ratio | Chrome Parity | Check |
|---|---|---|---:|---:|---:|---:|---|
| `speedometer_todomvc` | Speedometer 3.1 | JS + DOM + CSS + Layout | 116.96 | 14.60 | 8.01x | 12.48% | PASS |
| `jetstream_compute` | JetStream 3.0 | JS Engine (QuickJS vs V8) | 160.18 | 26.30 | 6.09x | 16.42% | PASS |
| `jetstream_regexp_json` | JetStream 3.0 | JS Engine (JSON/RegExp) | 35.16 | 10.30 | 3.41x | 29.29% | PASS |
| `motionmark_canvas` | MotionMark 1.3 | Canvas 2D + Skia Raster | 21.58 | 1.30 | 16.60x | 6.02% | PASS |
| `dromaeo_dom_query` | Dromaeo DOM Suite | blink/dom + blink/css Selector Match | 29.31 | 1.50 | 19.54x | 5.12% | PASS |
| `blink_html_parse` | Blink perf_tests / DebugBear HTML Parse | blink/dom HTML Parser | 59.73 | 23.90 | 2.50x | 40.01% | PASS |
| `blink_style_layout` | Blink perf_tests Layout | blink/css + blink/layout + blink/paint | 44.22 | 1.00 | 44.22x | 2.26% | PASS |

## 3. Top Bottlenecks Ranked by Gap to Chrome

1. **`blink_style_layout`** (blink/css + blink/layout + blink/paint): **44.22x** slower than Chrome (44.22 ms vs 1.00 ms, parity 2.26%)
2. **`dromaeo_dom_query`** (blink/dom + blink/css Selector Match): **19.54x** slower than Chrome (29.31 ms vs 1.50 ms, parity 5.12%)
3. **`motionmark_canvas`** (Canvas 2D + Skia Raster): **16.60x** slower than Chrome (21.58 ms vs 1.30 ms, parity 6.02%)
4. **`speedometer_todomvc`** (JS + DOM + CSS + Layout): **8.01x** slower than Chrome (116.96 ms vs 14.60 ms, parity 12.48%)
5. **`jetstream_compute`** (JS Engine (QuickJS vs V8)): **6.09x** slower than Chrome (160.18 ms vs 26.30 ms, parity 16.42%)
6. **`jetstream_regexp_json`** (JS Engine (JSON/RegExp)): **3.41x** slower than Chrome (35.16 ms vs 10.30 ms, parity 29.29%)
7. **`blink_html_parse`** (blink/dom HTML Parser): **2.50x** slower than Chrome (59.73 ms vs 23.90 ms, parity 40.01%)

## 4. Feedback Loop History

| # | Timestamp | Git SHA | Label | Composite Parity | Composite Ratio | Speedometer (ms) | JetStream Compute (ms) | HTML Parse (ms) |
|---:|---|---|---|---:|---:|---:|---:|---:|
| 1 | 2026-12-18T14:13:16Z | `fd2e911` | baseline | 11.65% | 8.59x | 108.66 | 152.44 | 59.95 |
| 2 | 2026-12-18T14:16:21Z | `fd2e911` | css-ruleset-and-selector-cache | 13.09% | 7.64x | 109.61 | 145.69 | 56.11 |
| 3 | 2026-12-18T14:23:35Z | `fd2e911` | gm3-flex-vars-wasm-bridge | 10.77% | 9.29x | 116.96 | 160.18 | 59.73 |

## 5. Running the Feedback Loop

```bash
# Run suite vs local Google Chrome, append to docs/data/benchmarks-history.jsonl, update docs/benchmarks-progress.md:
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --record --label "after optimization"

# Run CI regression check (fails if any benchmark regresses >15% vs last recorded run):
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --max-regression 15
```
