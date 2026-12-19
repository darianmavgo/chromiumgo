package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
)

func TestFindBookmarksAutofillReaderDarkAndAdBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Article Demo</title><style>
			body { background: #fff; color: #111; }
			@media (prefers-color-scheme: dark) { body { background: #111; color: #eee; } }
		</style></head><body>
			<article>
				<h1>Browser Ergonomics</h1>
				<p>ChromiumGo makes browsing fast and enjoyable with coregex search.</p>
				<p>Another paragraph mentioning ChromiumGo again.</p>
				<form>
					<input id="em" name="email" type="email" value="">
					<input id="identifierId" name="identifier" type="text" autocomplete="username webauthn" aria-label="Email or phone" value="">
				</form>
			</article>
		</body></html>`))
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "cgo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_ = st.UpsertAutofill(ctx, store.AutofillEntry{Name: "email", Value: "darian@example.com", Count: 10})

	f := fetch.New()
	s := NewSession(ctx, f, st, 800, 600, 1.0)
	defer s.Close()

	s.NewTab(srv.URL+"/", true)
	settleSession(t, s)

	// 1. Find-in-Page via coregex
	fr := s.FindInPage("chromiumgo", 0)
	if fr.Count < 2 || fr.Active != 1 {
		t.Fatalf("FindInPage = %+v, want >=2 matches active=1", fr)
	}
	fr2 := s.FindInPage("chromiumgo", 1)
	if fr2.Active != 2 {
		t.Fatalf("FindInPage next = %+v, want active=2", fr2)
	}
	_ = s.PageFrame() // exercises highlight painting

	// 2. Bookmarks
	if !s.ToggleBookmark() {
		t.Fatal("expected ToggleBookmark -> true")
	}
	if !s.Snapshot().IsBookmarked || len(s.ListBookmarks()) != 1 {
		t.Fatalf("expected bookmark persisted")
	}

	// 3. Inline Autofill + CopyText
	tab := s.ActiveTab()
	tab.Focused = tab.Page.Doc.ByID("em")
	sugs := s.AutofillSuggestions()
	if len(sugs) != 1 || sugs[0].Value != "darian@example.com" {
		t.Fatalf("AutofillSuggestions = %+v", sugs)
	}
	if !s.ApplyAutofill(sugs[0].Value) || s.CopyText() != "darian@example.com" {
		t.Fatalf("ApplyAutofill/CopyText failed: got %q", s.CopyText())
	}

	// 4. Reader Mode toggle
	if !s.ToggleReaderMode() || !s.Snapshot().ReaderMode {
		t.Fatal("expected ReaderMode on")
	}
	if !strings.Contains(s.ActiveTab().Page.Doc.TextContent(), "Reader Mode") {
		t.Fatal("expected Reader Mode document")
	}
	if s.ToggleReaderMode() || s.Snapshot().ReaderMode {
		t.Fatal("expected ReaderMode off")
	}

	// 5. Dark Mode toggle
	if !s.ToggleDarkMode() {
		t.Fatal("expected DarkMode on")
	}
	if s.ToggleDarkMode() {
		t.Fatal("expected DarkMode off")
	}

	// 6. coregex Tracker Blocker
	if !s.ToggleAdBlock() {
		t.Fatal("expected AdBlock on")
	}
	if !fetch.IsTrackerURL("https://www.googletagmanager.com/gtm.js?id=GTM-123") {
		t.Fatal("expected gtm.js blocked by IsTrackerURL")
	}
	if fetch.IsTrackerURL("https://en.wikipedia.org/wiki/Main_Page") {
		t.Fatal("expected wikipedia NOT blocked")
	}

	// 7. User-Agent configuration (preset, custom, reset) + persistence in store
	wantChrome := fetch.ResolveUserAgent("chrome")
	if got := s.SetUserAgent("chrome"); got != wantChrome {
		t.Fatalf("SetUserAgent(chrome) = %q, want %q", got, wantChrome)
	}
	if snap := s.Snapshot(); snap.UserAgent != wantChrome {
		t.Fatalf("Snapshot().UserAgent = %q, want %q", snap.UserAgent, wantChrome)
	}
	if stored, ok, _ := st.Get(ctx, "user_agent"); !ok || stored != wantChrome {
		t.Fatalf("stored user_agent = (%q, %v), want %q", stored, ok, wantChrome)
	}
	if got := s.SetUserAgent("CustomUA/1.0"); got != "CustomUA/1.0" {
		t.Fatalf("SetUserAgent(custom) = %q, want CustomUA/1.0", got)
	}
	if got := s.SetUserAgent("default"); got != fetch.SafariUserAgent {
		t.Fatalf("SetUserAgent(default) = %q, want %q", got, fetch.SafariUserAgent)
	}
	if _, ok, _ := st.Get(ctx, "user_agent"); ok {
		t.Fatal("expected stored user_agent deleted after reset to default")
	}

	// 8. Multi-token autocomplete="username webauthn" + name="identifier" matches saved "email"
	tab = s.ActiveTab()
	tab.Focused = tab.Page.Doc.ByID("identifierId")
	sugg := s.AutofillSuggestions()
	found := false
	for _, e := range sugg {
		if e.Value == "darian@example.com" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected email autofill suggestion for identifier/username webauthn input, got %+v", sugg)
	}
}
