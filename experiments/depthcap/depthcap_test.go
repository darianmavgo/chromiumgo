package depthcap

import (
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

func TestDepthAndAttrCapPruneAndFlatten(t *testing.T) {
	// document(0) -> html(1) -> body(2) -> div(3) -> div(4) -> div(5) -> a(6) [pruned!]
	raw := `<!doctype html><html><body>
		<div id="d3"><div id="d4"><div id="d5">
			<a data-a="1" data-b="2" data-c="3" data-d="4" data-e="5" href="/lost">deep link</a>
		</div></div></div>
		<a data-a="1" data-b="2" data-c="3" data-d="4" data-e="5" href="/dropped-href">shallow link</a>
	</body></html>`
	doc, err := dom.ParseString(raw)
	if err != nil {
		t.Fatal(err)
	}

	pruned, stPrune := Apply(doc, Config{MaxDepth: 5, MaxAttrs: 5, Mode: ModePrune})
	aPrune := Audit("test", "https://test", len(raw), doc, pruned, Config{MaxDepth: 5, MaxAttrs: 5, Mode: ModePrune}, stPrune)
	if aPrune.CappedLinksWithHref != 0 {
		t.Fatalf("expected 0 surviving links with href, got %d", aPrune.CappedLinksWithHref)
	}
	if aPrune.LinksLostHrefToAttr5 != 1 {
		t.Fatalf("expected 1 shallow link to lose href to 5-attr cap, got %d", aPrune.LinksLostHrefToAttr5)
	}
	if aPrune.Verdict == "INTACT" {
		t.Fatalf("expected breakage verdict, got %s", aPrune.Verdict)
	}

	flat, stFlat := Apply(doc, Config{MaxDepth: 5, MaxAttrs: 5, Mode: ModeFlatten})
	aFlat := Audit("test", "https://test", len(raw), doc, flat, Config{MaxDepth: 5, MaxAttrs: 5, Mode: ModeFlatten}, stFlat)
	if aFlat.CappedVisibleWords < aPrune.CappedVisibleWords {
		t.Fatalf("expected flatten to preserve more text than prune: flat=%d prune=%d", aFlat.CappedVisibleWords, aPrune.CappedVisibleWords)
	}
}
