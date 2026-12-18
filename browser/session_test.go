package browser

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func settleSession(t *testing.T, s *Session) {
	t.Helper()
	select {
	case r := <-s.Loads():
		s.Finish(r)
	case <-time.After(10 * time.Second):
		t.Fatal("session load did not finish")
	}
}

func TestResolveOmnibox(t *testing.T) {
	cases := []struct {
		in       string
		wantURL  string
		isSearch bool
	}{
		{"", URLNewTab, false},
		{"https://example.com", "https://example.com", false},
		{"example.com", "https://example.com", false},
		{"meet.google.com/abc-defg-hij", "https://meet.google.com/abc-defg-hij", false},
		{"localhost:8080/app", "http://localhost:8080/app", false},
		{"chromiumgo://history", "chromiumgo://history", false},
		{"how fast is chrome", "https://duckduckgo.com/html/?q=how+fast+is+chrome", true},
		{"golang", "https://duckduckgo.com/html/?q=golang", true},
	}
	for _, tc := range cases {
		got, search := ResolveOmnibox(tc.in, "")
		if got != tc.wantURL || search != tc.isSearch {
			t.Errorf("ResolveOmnibox(%q) = (%q, %v), want (%q, %v)", tc.in, got, search, tc.wantURL, tc.isSearch)
		}
	}
}

func TestSessionMultiTabAndOmnibox(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	one, two := site(t)

	s := NewSession(ctx, nil, nil, 800, 600, 2)
	defer s.Close()

	t1 := s.NewTab(one, true)
	settleSession(t, s)
	if s.ActiveTab().ID != t1.ID || t1.title() != "One" {
		t.Fatalf("tab1 title=%q url=%q", t1.title(), t1.url())
	}

	// Open a second tab in background, then switch to it.
	t2 := s.NewTab(two, false)
	settleSession(t, s)
	if s.ActiveTab().ID != t1.ID {
		t.Fatalf("background tab should not steal focus")
	}
	if !s.SelectTab(t2.ID) || s.ActiveTab().ID != t2.ID || t2.title() != "Two" {
		t.Fatalf("failed to select tab2")
	}

	// Omnibox suggestions should include history + open tab switch + search.
	sugs := s.Suggest("One")
	var foundTab, foundSearch bool
	for _, sg := range sugs {
		if sg.Kind == "tab" && sg.TabID == t1.ID {
			foundTab = true
		}
		if sg.Kind == "search" {
			foundSearch = true
		}
	}
	if !foundTab || !foundSearch {
		t.Fatalf("expected tab & search suggestions, got %+v", sugs)
	}

	// PageFrame should match device pixel dimensions (1600x1200 at scale 2).
	img := s.PageFrame()
	if img.Bounds().Dx() != 1600 || img.Bounds().Dy() != 1200 {
		t.Fatalf("PageFrame bounds = %v, want 1600x1200", img.Bounds())
	}

	// Closing active tab switches back to tab 1; closing last tab opens New Tab.
	s.CloseTab(t2.ID)
	if s.ActiveTab().ID != t1.ID {
		t.Fatalf("expected active tab1 after closing tab2")
	}
	s.CloseTab(t1.ID)
	settleSession(t, s)
	snap := s.Snapshot()
	if len(snap.Tabs) != 1 || snap.Tabs[0].URL != URLNewTab || !strings.Contains(snap.Tabs[0].Title, "New Tab") {
		t.Fatalf("expected fresh New Tab after closing last tab, got %+v", snap.Tabs)
	}
}

func TestSessionInteractiveInput(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html>
		<body style="margin:0">
			<form id="f"><input id="q" placeholder="Search..." style="width:200px;height:30px;padding:4px"></form>
			<div id="out">empty</div>
			<div id="ev"></div>
			<script>
				const q = document.getElementById("q");
				const ev = document.getElementById("ev");
				q.addEventListener("focus", () => { ev.textContent += "F"; });
				q.addEventListener("blur", () => { ev.textContent += "B"; });
				q.addEventListener("input", function(e) {
					document.getElementById("out").textContent = "typed:" + e.target.value;
				});
				document.getElementById("f").addEventListener("submit", function(e) {
					e.preventDefault();
					ev.textContent += "S";
				});
			</script>
		</body>`))
	}))
	defer srv.Close()

	s := NewSession(ctx, nil, nil, 800, 600, 1)
	defer s.Close()
	tab := s.NewTab(srv.URL, true)
	settleSession(t, s)

	// Click inside #q to focus it, type "Go!", Backspace -> "Go", press Enter (submits form), then Escape (blur).
	s.Click(40, 15, 1, false)
	if tab.Focused == nil || tab.Focused.Get("id") != "q" {
		t.Fatalf("expected #q focused, got %+v", tab.Focused)
	}
	s.KeyPress(Key{Rune: 'G'})
	s.KeyPress(Key{Rune: 'o'})
	s.KeyPress(Key{Rune: '!'})
	s.KeyPress(Key{Name: "Backspace"})
	s.KeyPress(Key{Name: "Enter"})
	s.KeyPress(Key{Name: "Escape"})

	if got := tab.Focused; got != nil {
		t.Fatalf("expected blur after Escape, still focused %+v", got)
	}
	if got := tab.Page.Doc.ByID("q").Get("value"); got != "Go" {
		t.Fatalf("input value = %q, want %q", got, "Go")
	}
	if out := tab.Page.Doc.ByID("out").TextContent(); out != "typed:Go" {
		t.Fatalf("JS input listener output = %q, want %q", out, "typed:Go")
	}
	if ev := tab.Page.Doc.ByID("ev").TextContent(); ev != "FSB" {
		t.Fatalf("lifecycle events = %q, want %q (Focus, Submit, Blur)", ev, "FSB")
	}
	// Verify PageFrame reuses backing framebuffer across calls.
	f1 := s.PageFrame()
	f2 := s.PageFrame()
	if &f1.Pix[0] != &f2.Pix[0] {
		t.Fatalf("expected PageFrame to reuse backing pixel buffer")
	}
}

func TestSessionGA4PasswordCheckboxTabPasteAndFormSubmit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var postedBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/signin" && r.Method == http.MethodPost {
			_ = r.ParseForm()
			postedBody = r.Form.Encode()
			_, _ = w.Write([]byte(`<!doctype html><title>Signed In</title><body><p id="done">ok</p></body>`))
			return
		}
		_, _ = w.Write([]byte(`<!doctype html>
		<body style="margin:0">
			<form action="/signin" method="POST">
				<input id="email" name="email" type="email" style="width:200px;height:28px">
				<input id="pw" name="pw" type="password" style="width:200px;height:28px">
				<input id="rem" name="rem" type="checkbox" value="yes">
			</form>
		</body>`))
	}))
	defer srv.Close()

	s := NewSession(ctx, nil, nil, 800, 600, 1)
	defer s.Close()
	tab := s.NewTab(srv.URL, true)
	settleSession(t, s)

	// Tab focuses #email, Paste inserts email, Tab moves focus to #pw.
	s.KeyPress(Key{Name: "Tab"})
	if tab.Focused == nil || tab.Focused.Get("id") != "email" {
		t.Fatalf("expected Tab to focus #email, got %+v", tab.Focused)
	}
	s.Paste("darian@example.com\n")
	if got := tab.Focused.Get("value"); got != "darian@example.com" {
		t.Fatalf("paste into email = %q", got)
	}

	s.KeyPress(Key{Name: "Tab"})
	if tab.Focused == nil || tab.Focused.Get("id") != "pw" {
		t.Fatalf("expected second Tab to focus #pw, got %+v", tab.Focused)
	}
	s.Paste("s3cr3t")
	pwBox := tab.Box.ByID("pw")
	if pwBox == nil || !pwBox.Focused || len(pwBox.Lines) != 1 || pwBox.Lines[0].Runs[0].Text != "••••••" {
		t.Fatalf("password field should mask with bullets and be focused: %+v", pwBox)
	}

	// Click checkbox to toggle checked state.
	remBox := tab.Box.ByID("rem")
	if remBox == nil {
		t.Fatal("missing checkbox box")
	}
	s.Click(remBox.X+4, remBox.Y+4, 1, false)
	if !tab.Page.Doc.ByID("rem").HasAttr("checked") {
		t.Fatal("expected checkbox click to set checked attribute")
	}

	// Shift+Tab back to #pw and press Enter -> native POST form submission!
	s.KeyPress(Key{Name: "Tab", Shift: true})
	s.KeyPress(Key{Name: "Enter"})
	settleSession(t, s)

	if tab.title() != "Signed In" {
		t.Fatalf("expected Signed In after POST form submit, got title=%q url=%q", tab.title(), tab.url())
	}
	if !strings.Contains(postedBody, "email=darian%40example.com") || !strings.Contains(postedBody, "pw=s3cr3t") || !strings.Contains(postedBody, "rem=yes") {
		t.Fatalf("unexpected POST form payload: %q", postedBody)
	}
}

func TestSessionGA3AsyncFetchAndLocationNav(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/api/lookup":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"step":"password","next":"/welcome"}`))
		case "/welcome":
			_, _ = w.Write([]byte(`<!doctype html><title>Welcome Account</title><body><h1>Signed In</h1></body>`))
		default:
			_, _ = w.Write([]byte(`<!doctype html>
			<body style="margin:0">
				<button id="next" style="width:120px;height:36px">Next</button>
				<div id="status">email</div>
				<script>
					document.getElementById("next").addEventListener("click", function() {
						fetch("/api/lookup", { method: "POST", body: "email=a@b.com" })
							.then(r => r.json())
							.then(data => {
								document.getElementById("status").textContent = "step:" + data.step;
								location.href = data.next;
							});
					});
				</script>
			</body>`))
		}
	}))
	defer srv.Close()

	s := NewSession(ctx, nil, nil, 800, 600, 1)
	defer s.Close()
	tab := s.NewTab(srv.URL, true)
	settleSession(t, s)

	// Click "Next" -> triggers async fetch POST -> pump Posted() -> DOM updates -> location.href navigates to /welcome!
	btn := tab.Box.ByID("next")
	if btn == nil {
		t.Fatal("missing #next button")
	}
	s.Click(btn.X+10, btn.Y+10, 1, false)

	// Wait for the async fetch callback posted by the background goroutine.
	select {
	case fn := <-s.ActivePosted():
		s.RunPosted(fn)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for async fetch completion on ActivePosted")
	}

	// location.href = "/welcome" should have launched a navigation!
	settleSession(t, s)
	if tab.title() != "Welcome Account" {
		t.Fatalf("expected location.href navigation to Welcome Account, got title=%q url=%q", tab.title(), tab.url())
	}
}

func TestSessionGoogleSignInFlowPaintOrderLabelAndSubmitButton(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var gotBody, gotOrigin, gotReferer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/v3/signin" && r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			gotBody = string(b)
			gotOrigin = r.Header.Get("Origin")
			gotReferer = r.Header.Get("Referer")
			_, _ = w.Write([]byte(`<!doctype html><title>2-Step Verification</title><body><h1>Enter password</h1></body>`))
			return
		}
		_, _ = w.Write([]byte(`<!doctype html>
		<style>
			.wrap { position: relative; min-height: 600px; }
			.backdrop { position: absolute; inset: 0; background: #fff; }
			.card { position: relative; width: 450px; margin: 0 auto; background: #fff; }
			.field { display: flex; position: relative; height: 56px; }
			.overlay { position: absolute; inset: 0; }
			#identifierNext { display: inline-block; background: #1a73e8; color: #fff; height: 36px; padding: 0 24px; }
		</style>
		<body style="margin:0"><div class="wrap">
			<div class="backdrop"></div>
			<div class="card">
				<form method="POST" action="/v3/signin">
					<label class="field">
						<input id="identifierId" name="identifier" type="text" style="width:370px;height:56px">
						<div class="overlay">Email or phone</div>
					</label>
					<input type="hidden" name="usi" value="tok123">
					<button id="identifierNext" name="action" value="1">Next</button>
				</form>
			</div>
		</div></body>`))
	}))
	defer srv.Close()

	s := NewSession(ctx, nil, nil, 1024, 700, 1)
	defer s.Close()
	tab := s.NewTab(srv.URL, true)
	settleSession(t, s)

	// Clicking inside the label overlay must NOT be blocked by .backdrop and MUST focus #identifierId.
	idBox := tab.Box.ByID("identifierId")
	if idBox == nil {
		t.Fatal("missing #identifierId box")
	}
	s.Click(idBox.X+20, idBox.Y+20, 1, false)
	if tab.Focused == nil || tab.Focused.Get("id") != "identifierId" {
		t.Fatalf("expected #identifierId focused via <label> click, got %v", tab.Focused)
	}
	s.Paste("user@gmail.com")

	// Clicking <button id="identifierNext" name="action" value="1"> submits the form with action=1.
	nextBox := tab.Box.ByID("identifierNext")
	if nextBox == nil {
		t.Fatal("missing #identifierNext box")
	}
	if nextBox.H < 30 {
		t.Fatalf("expected #identifierNext button height >= 30, got %.1f", nextBox.H)
	}
	s.Click(nextBox.X+10, nextBox.Y+10, 1, false)
	settleSession(t, s)

	if tab.title() != "2-Step Verification" {
		t.Fatalf("expected title '2-Step Verification', got %q (url=%q)", tab.title(), tab.url())
	}
	for _, want := range []string{"identifier=user%40gmail.com", "usi=tok123", "action=1"} {
		if !strings.Contains(gotBody, want) {
			t.Fatalf("POST body %q missing %q", gotBody, want)
		}
	}
	if gotOrigin != srv.URL || gotReferer == "" {
		t.Fatalf("expected Origin=%q and non-empty Referer, got Origin=%q Referer=%q", srv.URL, gotOrigin, gotReferer)
	}
}

func TestSessionChromeMacKeybindings(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := NewSession(ctx, nil, nil, 800, 600, 2)
	defer s.Close()

	// Open about tab, navigate to history, test Cmd+Left (Back) and Cmd+Right (Forward).
	t1 := s.NewTab(URLAbout, true)
	settleSession(t, s)
	s.NavigateTab(t1.ID, URLHistory)
	settleSession(t, s)
	if t1.url() != URLHistory {
		t.Fatalf("expected %q, got %q", URLHistory, t1.url())
	}

	s.KeyPress(Key{Name: "Left", Meta: true})
	settleSession(t, s)
	if t1.url() != URLAbout {
		t.Fatalf("expected Cmd+Left to go Back to %q, got %q", URLAbout, t1.url())
	}
	s.KeyPress(Key{Name: "Right", Meta: true})
	settleSession(t, s)
	if t1.url() != URLHistory {
		t.Fatalf("expected Cmd+Right to go Forward to %q, got %q", URLHistory, t1.url())
	}

	// Duplicate tab and close it, then reopen via Cmd+Shift+T.
	dup := s.DuplicateTab(t1.ID)
	settleSession(t, s)
	if dup == nil || dup.url() != URLHistory || len(s.tabs) != 2 {
		t.Fatalf("DuplicateTab failed: dup=%v tabs=%d", dup, len(s.tabs))
	}
	s.CloseTab(dup.ID)
	if len(s.tabs) != 1 {
		t.Fatalf("expected 1 tab after CloseTab, got %d", len(s.tabs))
	}
	s.KeyPress(Key{Rune: 't', Meta: true, Shift: true})
	settleSession(t, s)
	if len(s.tabs) != 2 || s.ActiveTab().url() != URLHistory {
		t.Fatalf("expected Cmd+Shift+T to reopen %q, got tabs=%d active=%q", URLHistory, len(s.tabs), s.ActiveTab().url())
	}

	// Zoom in (Cmd+=), Zoom out (Cmd+-), Zoom reset (Cmd+0).
	if s.Zoom() != 1.0 {
		t.Fatalf("initial zoom = %v, want 1.0", s.Zoom())
	}
	s.KeyPress(Key{Rune: '=', Meta: true})
	if s.Zoom() <= 1.0 {
		t.Fatalf("Cmd+= zoom = %v, want > 1.0", s.Zoom())
	}
	s.KeyPress(Key{Rune: '+', Meta: true, Shift: true})
	if s.Zoom() <= 1.10 {
		t.Fatalf("Cmd++ zoom = %v, want > 1.10", s.Zoom())
	}
	s.KeyPress(Key{Rune: '-', Meta: true})
	if s.Zoom() != 1.10 {
		t.Fatalf("Cmd+- zoom = %v, want 1.10", s.Zoom())
	}
	s.KeyPress(Key{Rune: '0', Meta: true})
	if s.Zoom() != 1.0 {
		t.Fatalf("Cmd+0 zoom = %v, want 1.0", s.Zoom())
	}

	// Scroll to bottom (Cmd+Down) and top (Cmd+Up).
	tActive := s.ActiveTab()
	tActive.DocH = 2000
	s.KeyPress(Key{Name: "Down", Meta: true})
	if tActive.ScrollY <= 0 {
		t.Fatalf("expected Cmd+Down to scroll to bottom, got ScrollY=%v", tActive.ScrollY)
	}
	s.KeyPress(Key{Name: "Up", Meta: true})
	if tActive.ScrollY != 0 {
		t.Fatalf("expected Cmd+Up to scroll to top, got ScrollY=%v", tActive.ScrollY)
	}

	// deleteLastWord helper for Opt+Backspace / Ctrl+W.
	if got := deleteLastWord("hello world"); got != "hello " {
		t.Fatalf("deleteLastWord('hello world') = %q, want 'hello '", got)
	}
	if got := deleteLastWord("hello   "); got != "" {
		t.Fatalf("deleteLastWord('hello   ') = %q, want ''", got)
	}
}




