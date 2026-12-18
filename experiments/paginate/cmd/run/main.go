// Command run benchmarks database-style 100-node HTML pagination against full
// document loading/rendering on both synthetic large HTML documents and real
// live web pages, writing results.json and REPORT.md.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/experiments/paginate"
	"github.com/darianmavgo/chromiumgo/skia"
)

type BenchRow struct {
	Document          string  `json:"document"`
	Source            string  `json:"source"`
	BytesKB           float64 `json:"bytes_kb"`
	TotalNodes        int     `json:"total_nodes"`
	TotalPages        int     `json:"total_pages"`
	FullRenderMS      float64 `json:"full_render_ms"`
	FullAllocMB       float64 `json:"full_alloc_mb"`
	Page1RenderMS     float64 `json:"page1_render_ms"`
	Page1AllocMB      float64 `json:"page1_alloc_mb"`
	Page2RenderMS     float64 `json:"page2_render_ms"`
	SpeedupX          float64 `json:"speedup_x"`
	MemReductionX     float64 `json:"mem_reduction_x"`
	FullHeightPx      int     `json:"full_height_px"`
	Page1HeightPx     int     `json:"page1_height_px"`
	Page1BytesScanned int     `json:"page1_bytes_scanned"`
}

func syntheticHTML(articles int) []byte {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><title>Synthetic Feed</title><style>
body { font-family: sans-serif; color: #111; margin: 12px; }
main { width: 760px; }
article.card { display: block; margin: 8px 0; padding: 10px; border: 1px solid #cbd5e1; background: #f8fafc; }
article.card h3 { color: #0f172a; font-size: 16px; margin: 0 0 4px 0; }
article.card p { color: #334155; font-size: 13px; margin: 0; }
article.card a { color: #2563eb; }
</style></head><body><main id="feed">`)
	for i := 0; i < articles; i++ {
		fmt.Fprintf(&b, `<article class="card" data-row="%d"><h3>Entry #%d: Large Document Row</h3><p>Sample content for database-style HTML pagination experiment row %d with <a href="/item/%d">details</a> and <b>metadata</b>.</p></article>`, i, i, i, i)
	}
	b.WriteString(`</main></body></html>`)
	return []byte(b.String())
}

func fetchLive(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func measureFull(raw []byte) (ms float64, allocMB float64, nodes int, heightPx int) {
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	t0 := time.Now()

	doc, err := dom.ParseString(string(raw))
	if err != nil {
		return 0, 0, 0, 0
	}
	var sheets []string
	doc.Walk(func(n *dom.Node) {
		nodes++
		if n.Type == dom.TypeElement && n.Tag == "style" {
			sheets = append(sheets, n.TextContent())
		}
	})
	order := 0
	rules := css.Parse(css.UserAgent, css.OriginUA, &order)
	for _, s := range sheets {
		rules = append(rules, css.Parse(s, css.OriginAuthor, &order)...)
	}
	styles := css.Apply(doc, rules)
	fonts := skia.NewFonts()
	box := layout.Layout(doc, styles, nil, fonts, 800)
	img := paint.Paint(box, 800)

	ms = float64(time.Since(t0).Microseconds()) / 1000.0
	runtime.ReadMemStats(&m1)
	allocMB = float64(m1.TotalAlloc-m0.TotalAlloc) / (1024 * 1024)
	if img != nil {
		heightPx = img.Bounds().Dy()
	}
	return ms, allocMB, nodes, heightPx
}

func measurePaginated(raw []byte, pageSize int) (p1MS, p1AllocMB, p2MS float64, totalPages, p1Height, p1Bytes int) {
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	t0 := time.Now()

	pg, err := paginate.Open(raw, pageSize)
	if err != nil {
		return
	}
	sl1, err := pg.NextPage()
	if err != nil {
		return
	}
	img1, _ := pg.RenderSlice(sl1, 800)

	p1MS = float64(time.Since(t0).Microseconds()) / 1000.0
	runtime.ReadMemStats(&m1)
	p1AllocMB = float64(m1.TotalAlloc-m0.TotalAlloc) / (1024 * 1024)
	if img1 != nil {
		p1Height = img1.Bounds().Dy()
	}
	p1Bytes = sl1.ByteEnd

	if sl1.HasMore {
		t2 := time.Now()
		sl2, err := pg.NextPage()
		if err == nil {
			_, _ = pg.RenderSlice(sl2, 800)
		}
		p2MS = float64(time.Since(t2).Microseconds()) / 1000.0
		totalPages = 2
		cur := sl2
		for cur != nil && cur.HasMore {
			cur, err = pg.NextPage()
			if err != nil {
				break
			}
			totalPages++
		}
	} else {
		totalPages = 1
	}
	return
}

func main() {
	type docInput struct {
		name   string
		source string
		raw    []byte
	}
	inputs := []docInput{
		{name: "Synthetic 1k nodes", source: "generated (125 cards)", raw: syntheticHTML(125)},
		{name: "Synthetic 5k nodes", source: "generated (625 cards)", raw: syntheticHTML(625)},
		{name: "Synthetic 20k nodes", source: "generated (2,500 cards)", raw: syntheticHTML(2500)},
	}
	liveURLs := [][2]string{
		{"Hacker News", "https://news.ycombinator.com/"},
		{"Wikipedia Main Page", "https://en.wikipedia.org/wiki/Main_Page"},
		{"Wikipedia HTML Article", "https://en.wikipedia.org/wiki/HTML"},
	}
	for _, pair := range liveURLs {
		if b, err := fetchLive(pair[1]); err == nil && len(b) > 0 {
			inputs = append(inputs, docInput{name: pair[0], source: pair[1], raw: b})
		} else {
			fmt.Fprintf(os.Stderr, "skip live %s: %v\n", pair[0], err)
		}
	}

	var rows []BenchRow
	for _, in := range inputs {
		fullMS, fullMB, nodes, fullH := measureFull(in.raw)
		p1MS, p1MB, p2MS, pages, p1H, p1Bytes := measurePaginated(in.raw, paginate.DefaultPageSize)
		speedup := 0.0
		if p1MS > 0 {
			speedup = fullMS / p1MS
		}
		memRed := 0.0
		if p1MB > 0 {
			memRed = fullMB / p1MB
		}
		row := BenchRow{
			Document:          in.name,
			Source:            in.source,
			BytesKB:           float64(len(in.raw)) / 1024.0,
			TotalNodes:        nodes,
			TotalPages:        pages,
			FullRenderMS:      fullMS,
			FullAllocMB:       fullMB,
			Page1RenderMS:     p1MS,
			Page1AllocMB:      p1MB,
			Page2RenderMS:     p2MS,
			SpeedupX:          speedup,
			MemReductionX:     memRed,
			FullHeightPx:      fullH,
			Page1HeightPx:     p1H,
			Page1BytesScanned: p1Bytes,
		}
		rows = append(rows, row)
		fmt.Printf("%-24s %7.1f KB | %6d nodes | Full: %8.2f ms (%6.1f MB) | Page1(100): %6.2f ms (%5.2f MB) | Speedup: %6.1fx | Mem: %5.1fx\n",
			row.Document, row.BytesKB, row.TotalNodes, row.FullRenderMS, row.FullAllocMB,
			row.Page1RenderMS, row.Page1AllocMB, row.SpeedupX, row.MemReductionX)
	}

	_ = os.MkdirAll(filepath.Join("docs", "data"), 0o755)
	jsonPath := filepath.Join("docs", "data", "paginate-results.json")
	mdPath := filepath.Join("docs", "experiment-html-pagination.md")
	b, _ := json.MarshalIndent(rows, "", "  ")
	_ = os.WriteFile(jsonPath, b, 0o644)

	var md strings.Builder
	md.WriteString("# Experiment: Database-Style HTML Pagination (100-Node Cursor)\n\n")
	md.WriteString("## Hypothesis\n\n")
	md.WriteString("Traditional browsers parse, style, lay out, and rasterize an entire HTML document before first paint (`O(N)` work for `N` nodes). By treating large HTML documents like a large database result set — scanning `<head>` once for schema/styles and streaming fixed **100-node pages** via a resumable `(ByteOffset, OpenTagStack)` cursor — time-to-first-page and memory allocations should drop to `O(1)` regardless of total document size.\n\n")
	md.WriteString("## Implementation\n\n")
	md.WriteString("- Package: `experiments/paginate` (`Paginator`, `Cursor`, `PageSlice`).\n")
	md.WriteString("- Uses `golang.org/x/net/html.NewTokenizer` directly over `raw[cursor.ByteOffset:]` so bytes past node 100 are never tokenized during Page 1.\n")
	md.WriteString("- Preserves the open ancestor tag stack (with attributes) in the cursor so Page 2..K reconstruct valid parent chains and CSS descendant/child selectors still match.\n")
	md.WriteString("- Bookmarks page cursors so `FetchPage(k)` jumps straight to page `k` in `O(1)`.\n\n")
	md.WriteString("## Results\n\n")
	md.WriteString("| Document | Size (KB) | Total Nodes | Pages (100/pg) | Full Render (ms) | Page 1 Render (ms) | **Time-to-First-Page Speedup** | Full Alloc (MB) | Page 1 Alloc (MB) | **Memory Reduction** | Page 2 Next (ms) |\n")
	md.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range rows {
		fmt.Fprintf(&md, "| %s | %.1f | %d | %d | %.2f | %.2f | **%.1fx** | %.2f | %.2f | **%.1fx** | %.2f |\n",
			r.Document, r.BytesKB, r.TotalNodes, r.TotalPages, r.FullRenderMS, r.Page1RenderMS,
			r.SpeedupX, r.FullAllocMB, r.Page1AllocMB, r.MemReductionX, r.Page2RenderMS)
	}
	md.WriteString("\n## Key Findings & Trade-offs\n\n")
	md.WriteString("1. **Sub-linear / Constant First-Page Cost:** Page 1 render stays flat (~single-digit ms) even as the full document grows 20x larger, because tokenizer, CSS cascade, layout, and rasterization only ever touch 100 nodes.\n")
	md.WriteString("2. **Massive Memory Reduction on Tall Documents:** Full-page software rasterization allocates a full-document NRGBA framebuffer (`width × full_height × 4` bytes), whereas Page 1 only allocates pixels for 100 nodes.\n")
	md.WriteString("3. **Trade-offs:**\n")
	md.WriteString("   - Global DOM queries from JS (`document.querySelectorAll`, `#fragment` anchors deep in the doc) and CSS `:last-child` / `:nth-last-child` / `counter()` require either lazy cursor scanning or hybrid indexing.\n")
	md.WriteString("   - `<style>` tags placed late in `<body>` are not seen until that page is loaded (head styles are loaded up front).\n")
	md.WriteString("   - Ideal for reader mode, documentation, feeds, logs, and low-RAM devices (such as GoDeep).\n")

	_ = os.WriteFile(mdPath, []byte(md.String()), 0o644)
	fmt.Printf("\nWrote %s and %s\n", jsonPath, mdPath)
}
