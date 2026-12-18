package paginate

import (
	"fmt"
	"strings"
	"testing"
)

func buildLargeHTML(items int) []byte {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><title>Big Doc</title><style>
body { font-family: sans-serif; color: #111; }
main > article.post { padding: 8px; margin: 4px 0; border: 1px solid #ccc; }
.post h2 { color: #1d4ed8; font-size: 18px; }
</style></head><body><main id="feed">`)
	for i := 0; i < items; i++ {
		fmt.Fprintf(&b, `<article class="post" data-id="%d"><h2>Post %d</h2><p>Body paragraph for item %d with <a href="/p/%d">read more</a>.</p></article>`, i, i, i, i)
	}
	b.WriteString(`</main></body></html>`)
	return []byte(b.String())
}

func TestPaginationFirst100AndCursorResume(t *testing.T) {
	raw := buildLargeHTML(250) // ~2000+ body nodes
	pg, err := Open(raw, 100)
	if err != nil {
		t.Fatal(err)
	}
	if pg.Title() != "Big Doc" {
		t.Fatalf("Title = %q, want Big Doc", pg.Title())
	}

	p1, err := pg.NextPage()
	if err != nil {
		t.Fatal(err)
	}
	if p1.PageNum != 1 || p1.NodeCount != 100 || !p1.HasMore {
		t.Fatalf("unexpected page 1: num=%d count=%d more=%v", p1.PageNum, p1.NodeCount, p1.HasMore)
	}
	img1, box1 := pg.RenderSlice(p1, 800)
	if img1 == nil || box1 == nil || img1.Bounds().Dy() < 50 {
		t.Fatalf("failed to render page 1")
	}

	// Page 2 must resume from cursor with <main id="feed"> ancestor preserved.
	p2, err := pg.NextPage()
	if err != nil {
		t.Fatal(err)
	}
	if p2.PageNum != 2 || p2.NodeCount != 100 || p2.ByteStart != p1.ByteEnd {
		t.Fatalf("unexpected page 2: num=%d count=%d start=%d prevEnd=%d", p2.PageNum, p2.NodeCount, p2.ByteStart, p1.ByteEnd)
	}
	if p2.Doc.ByID("feed") == nil {
		t.Fatalf("page 2 lost ancestor <main id='feed'>")
	}

	// Drain remaining pages and verify total text coverage includes Post 0 and Post 249.
	allText := p1.Doc.TextContent() + " " + p2.Doc.TextContent()
	pages := 2
	for p2.HasMore {
		p2, err = pg.NextPage()
		if err != nil {
			t.Fatal(err)
		}
		allText += " " + p2.Doc.TextContent()
		pages++
	}
	if !strings.Contains(allText, "Post 0") || !strings.Contains(allText, "Post 249") {
		t.Fatalf("missing boundary posts across %d pages", pages)
	}

	// Seeking back to page 1 should match original page 1 byte range.
	again, err := pg.FetchPage(1)
	if err != nil {
		t.Fatal(err)
	}
	if again.ByteStart != p1.ByteStart || again.ByteEnd != p1.ByteEnd {
		t.Fatalf("FetchPage(1) range mismatch: %d..%d vs %d..%d", again.ByteStart, again.ByteEnd, p1.ByteStart, p1.ByteEnd)
	}
}
