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

- **Timestamp:** `2026-12-18T15:33:40Z`
- **Git SHA:** `0d02358` (grid-radius-cover-fast-paint)
- **Environment:** `linux/amd64`, `go1.26.0`
- **Reference Browser:** `Google Chrome 158.0.8127.36`
- **Composite Chrome Parity Index (geometric mean):** **11.17%** (median **8.95x** slower than Chrome)

| Benchmark | Published Suite | Subsystem | ChromiumGo (ms) | Chrome (ms) | Slowdown Ratio | Chrome Parity | Check |
|---|---|---|---:|---:|---:|---:|---|
| `speedometer_todomvc` | Speedometer 3.1 | JS + DOM + CSS + Layout | 113.94 | 12.70 | 8.97x | 11.15% | PASS |
| `jetstream_compute` | JetStream 3.0 | JS Engine (QuickJS vs V8) | 145.89 | 33.80 | 4.32x | 23.17% | PASS |
| `jetstream_regexp_json` | JetStream 3.0 | JS Engine (JSON/RegExp) | 34.82 | 8.80 | 3.96x | 25.27% | PASS |
| `motionmark_canvas` | MotionMark 1.3 | Canvas 2D + Skia Raster | 19.78 | 1.10 | 17.98x | 5.56% | PASS |
| `dromaeo_dom_query` | Dromaeo DOM Suite | blink/dom + blink/css Selector Match | 28.43 | 1.50 | 18.95x | 5.28% | PASS |
| `blink_html_parse` | Blink perf_tests / DebugBear HTML Parse | blink/dom HTML Parser | 58.46 | 25.30 | 2.31x | 43.28% | PASS |
| `blink_style_layout` | Blink perf_tests Layout | blink/css + blink/layout + blink/paint | 45.73 | 1.20 | 38.11x | 2.62% | PASS |

## 3. Top Bottlenecks Ranked by Gap to Chrome

1. **`blink_style_layout`** (blink/css + blink/layout + blink/paint): **38.11x** slower than Chrome (45.73 ms vs 1.20 ms, parity 2.62%)
2. **`dromaeo_dom_query`** (blink/dom + blink/css Selector Match): **18.95x** slower than Chrome (28.43 ms vs 1.50 ms, parity 5.28%)
3. **`motionmark_canvas`** (Canvas 2D + Skia Raster): **17.98x** slower than Chrome (19.78 ms vs 1.10 ms, parity 5.56%)
4. **`speedometer_todomvc`** (JS + DOM + CSS + Layout): **8.97x** slower than Chrome (113.94 ms vs 12.70 ms, parity 11.15%)
5. **`jetstream_compute`** (JS Engine (QuickJS vs V8)): **4.32x** slower than Chrome (145.89 ms vs 33.80 ms, parity 23.17%)
6. **`jetstream_regexp_json`** (JS Engine (JSON/RegExp)): **3.96x** slower than Chrome (34.82 ms vs 8.80 ms, parity 25.27%)
7. **`blink_html_parse`** (blink/dom HTML Parser): **2.31x** slower than Chrome (58.46 ms vs 25.30 ms, parity 43.28%)

## 4. Feedback Loop History

| # | Timestamp | Git SHA | Label | Composite Parity | Composite Ratio | Speedometer (ms) | JetStream Compute (ms) | HTML Parse (ms) |
|---:|---|---|---|---:|---:|---:|---:|---:|
| 1 | 2026-12-18T14:13:16Z | `fd2e911` | baseline | 11.65% | 8.59x | 108.66 | 152.44 | 59.95 |
| 2 | 2026-12-18T14:16:21Z | `fd2e911` | css-ruleset-and-selector-cache | 13.09% | 7.64x | 109.61 | 145.69 | 56.11 |
| 3 | 2026-12-18T14:23:35Z | `fd2e911` | gm3-flex-vars-wasm-bridge | 10.77% | 9.29x | 116.96 | 160.18 | 59.73 |
| 4 | 2026-12-18T15:33:40Z | `0d02358` | grid-radius-cover-fast-paint | 11.17% | 8.95x | 113.94 | 145.89 | 58.46 |

## 5. Running the Feedback Loop

```bash
# Run suite vs local Google Chrome, append to docs/data/benchmarks-history.jsonl, update docs/benchmarks-progress.md:
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --record --label "after optimization"

# Run CI regression check (fails if any benchmark regresses >15% vs last recorded run):
CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --max-regression 15
```
