# Experiment: Database-Style HTML Pagination (100-Node Cursor)

## Hypothesis

Traditional browsers parse, style, lay out, and rasterize an entire HTML document before first paint (`O(N)` work for `N` nodes). By treating large HTML documents like a large database result set — scanning `<head>` once for schema/styles and streaming fixed **100-node pages** via a resumable `(ByteOffset, OpenTagStack)` cursor — time-to-first-page and memory allocations should drop to `O(1)` regardless of total document size.

## Implementation

- Package: `experiments/paginate` (`Paginator`, `Cursor`, `PageSlice`).
- Uses `golang.org/x/net/html.NewTokenizer` directly over `raw[cursor.ByteOffset:]` so bytes past node 100 are never tokenized during Page 1.
- Preserves the open ancestor tag stack (with attributes) in the cursor so Page 2..K reconstruct valid parent chains and CSS descendant/child selectors still match.
- Bookmarks page cursors so `FetchPage(k)` jumps straight to page `k` in `O(1)`.

## Results

| Document | Size (KB) | Total Nodes | Pages (100/pg) | Full Render (ms) | Page 1 Render (ms) | **Time-to-First-Page Speedup** | Full Alloc (MB) | Page 1 Alloc (MB) | **Memory Reduction** | Page 2 Next (ms) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Synthetic 1k nodes | 26.8 | 1385 | 14 | 138.70 | 10.39 | **13.4x** | 33.68 | 2.56 | **13.1x** | 8.36 |
| Synthetic 5k nodes | 133.7 | 6885 | 69 | 706.51 | 13.56 | **52.1x** | 167.60 | 2.56 | **65.4x** | 10.09 |
| Synthetic 20k nodes | 540.6 | 27510 | 276 | 3449.82 | 9.91 | **348.0x** | 669.95 | 2.56 | **261.5x** | 8.44 |
| Hacker News | 30.7 | 1195 | 12 | 33.90 | 1.61 | **21.0x** | 4.09 | 0.37 | **11.1x** | 2.37 |
| Wikipedia Main Page | 256.8 | 4037 | 33 | 179.94 | 2.94 | **61.3x** | 49.62 | 1.66 | **29.9x** | 2.45 |
| Wikipedia HTML Article | 786.8 | 15512 | 127 | 1191.08 | 6.25 | **190.6x** | 184.88 | 1.66 | **111.4x** | 5.38 |

## Key Findings & Trade-offs

1. **Sub-linear / Constant First-Page Cost:** Page 1 render stays flat (~single-digit ms) even as the full document grows 20x larger, because tokenizer, CSS cascade, layout, and rasterization only ever touch 100 nodes.
2. **Massive Memory Reduction on Tall Documents:** Full-page software rasterization allocates a full-document NRGBA framebuffer (`width × full_height × 4` bytes), whereas Page 1 only allocates pixels for 100 nodes.
3. **Trade-offs:**
   - Global DOM queries from JS (`document.querySelectorAll`, `#fragment` anchors deep in the doc) and CSS `:last-child` / `:nth-last-child` / `counter()` require either lazy cursor scanning or hybrid indexing.
   - `<style>` tags placed late in `<body>` are not seen until that page is loaded (head styles are loaded up front).
   - Ideal for reader mode, documentation, feeds, logs, and low-RAM devices (such as GoDeep).
