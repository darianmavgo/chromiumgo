package content

import (
	"context"
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

func TestESModuleExecution(t *testing.T) {
	html := `<!doctype html><html><body>
<div id="out">before</div>
<script type="module">
import { noop } from './noop.js';
export const version = 2;
export default function init() {
	document.getElementById('out').textContent = 'module-ok-' + version;
}
init();
</script>
</body></html>`
	p, err := LoadHTMLWithOptions(context.Background(), "https://example.test/", html, Options{
		ViewportWidth: 800,
	})
	if err != nil {
		t.Fatalf("LoadHTMLWithOptions: %v", err)
	}
	if len(p.JSErrors) > 0 {
		t.Fatalf("unexpected JS errors: %v", p.JSErrors)
	}
	var out *dom.Node
	p.Doc.Walk(func(n *dom.Node) {
		if n.Get("id") == "out" {
			out = n
		}
	})
	if out == nil || !strings.Contains(out.TextContent(), "module-ok-2") {
		t.Fatalf("expected out='module-ok-2', got %v (warnings=%v)", out, p.Warnings)
	}
}

func TestESModuleMinifiedExport(t *testing.T) {
	html := `<!doctype html><html><body>
<div id="m">0</div>
<script type="module">const a=42;document.getElementById('m').textContent=String(a);export{a as answer};</script>
</body></html>`
	p, err := LoadHTMLWithOptions(context.Background(), "https://example.test/", html, Options{
		ViewportWidth: 800,
	})
	if err != nil {
		t.Fatalf("LoadHTMLWithOptions: %v", err)
	}
	if len(p.JSErrors) > 0 {
		t.Fatalf("unexpected JS errors on minified module: %v", p.JSErrors)
	}
	var out *dom.Node
	p.Doc.Walk(func(n *dom.Node) {
		if n.Get("id") == "m" {
			out = n
		}
	})
	if out == nil || out.TextContent() != "42" {
		t.Fatalf("expected m='42', got %v", out)
	}
}
