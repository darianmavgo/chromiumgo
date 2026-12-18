package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/fetch"
)

func TestDevToolsConsoleNetworkDOMAndReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"pong":true}`))
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>DevTools Test</title>
<style>#box { display: block; width: 200px; height: 40px; color: #ff0000; }</style>
</head><body>
<div id="box" class="banner">Initial</div>
<button id="go">Go</button>
<script>
console.log("boot-ok");
console.warn("soft-warn");
fetch("/api/ping").then(r => r.text()).then(t => {
  console.log("api=" + t);
  document.getElementById("box").textContent = "Loaded";
});
</script>
</body></html>`))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	s := NewSession(ctx, fetch.New(), nil, 800, 600, 1.0)
	defer s.Close()

	tab := s.NewTab(srv.URL+"/", true)
	res := <-s.Loads()
	s.Finish(res)

	// Drain any posted async fetch callbacks.
	for i := 0; i < 8; i++ {
		select {
		case fn := <-s.ActivePosted():
			s.RunPosted(fn)
		default:
		}
	}

	st := s.DevToolsSnapshot(tab.ID)
	if st.TabID != tab.ID || st.DOMNodes == 0 || st.LayoutBoxes == 0 {
		t.Fatalf("unexpected DevToolsSnapshot stats: %+v", st)
	}
	foundBoot := false
	for _, c := range st.Console {
		if c.Level == "log" && strings.Contains(c.Text, "boot-ok") {
			foundBoot = true
		}
	}
	if !foundBoot {
		t.Fatalf("missing boot-ok in console: %+v", st.Console)
	}
	foundDoc, foundFetch := false, false
	for _, n := range st.Network {
		if n.Kind == "document" && n.Status == 200 {
			foundDoc = true
		}
		if n.Kind == "fetch" && strings.Contains(n.URL, "/api/ping") && n.Status == 200 {
			foundFetch = true
		}
	}
	if !foundDoc || !foundFetch {
		t.Fatalf("expected document + fetch network entries, got: %+v", st.Network)
	}

	// Evaluate live JS that mutates the DOM and returns a value.
	ev := s.DevToolsEval(tab.ID, `document.getElementById("box").textContent = "Mutated"; document.title`)
	if !ev.OK || !strings.Contains(ev.Value, "DevTools Test") {
		t.Fatalf("DevToolsEval unexpected result: %+v", ev)
	}
	if !s.DirtyFrame() {
		t.Fatal("expected DirtyFrame=true after DOM mutation via DevToolsEval")
	}

	// Query DOM via CSS selector and verify layout rect + computed style.
	domRes := s.DevToolsDOM(tab.ID, "#box", 10)
	if domRes.Error != "" || domRes.Total != 1 || len(domRes.Elements) != 1 {
		t.Fatalf("DevToolsDOM(#box) unexpected: %+v", domRes)
	}
	el := domRes.Elements[0]
	if el.Text != "Mutated" || el.Rect == nil || el.Rect.W < 190 {
		t.Fatalf("unexpected matched element: %+v", el)
	}
	if el.Computed["color"] != "#ff0000" {
		t.Fatalf("expected computed color #ff0000, got %+v", el.Computed)
	}

	// Report Markdown contains URL, console, and network sections.
	rep := s.DevToolsReport(tab.ID)
	if !strings.Contains(rep, "## ChromiumGo Diagnostics") || !strings.Contains(rep, "/api/ping") {
		t.Fatalf("unexpected report:\n%s", rep)
	}

	// Clear console and verify empty.
	s.DevToolsClear(tab.ID, "console")
	if got := s.DevToolsSnapshot(tab.ID).Console; len(got) != 0 {
		t.Fatalf("expected empty console after clear, got %d entries", len(got))
	}
}
