package browser

import (
	"fmt"
	"html"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/coregx/coregex"
	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/skia"
	"github.com/darianmavgo/chromiumgo/store"
)

// FindMatch is a single matched text run rectangle in CSS document coordinates.
type FindMatch struct {
	X, Y, W, H float64
	Text       string
}

// FindResult summarizes Find-in-Page matches for the active tab.
type FindResult struct {
	Query  string `json:"query"`
	Count  int    `json:"count"`
	Active int    `json:"active"` // 1-based index of active match (0 if Count == 0)
}

// FindInPage searches the active tab's laid-out text runs using coregex
// (supporting case-insensitive substring or /regex/ patterns), scrolls to the
// active match, and marks the viewport dirty so yellow/orange highlights paint.
func (s *Session) FindInPage(query string, step int) FindResult {
	t := s.ActiveTab()
	if t == nil {
		return FindResult{Query: query}
	}
	q := strings.TrimSpace(query)
	if q == "" {
		t.findQuery = ""
		t.findMatches = nil
		t.findActive = -1
		s.dirtyFrame = true
		return FindResult{}
	}

	var re *coregex.Regexp
	if len(q) > 2 && strings.HasPrefix(q, "/") && strings.HasSuffix(q, "/") {
		if compiled, err := coregex.Compile("(?i)" + q[1:len(q)-1]); err == nil {
			re = compiled
		}
	}
	if re == nil {
		var err error
		re, err = coregex.Compile("(?i)" + coregex.QuoteMeta(q))
		if err != nil {
			return FindResult{Query: q}
		}
	}

	var matches []FindMatch
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b == nil {
			return
		}
		for _, ln := range b.Lines {
			for _, r := range ln.Runs {
				if r.Text == "" {
					continue
				}
				if loc := re.FindStringIndex(r.Text); loc != nil {
					matches = append(matches, FindMatch{
						X:    r.X,
						Y:    ln.Y,
						W:    math.Max(r.W, 12),
						H:    math.Max(ln.H, 14),
						Text: r.Text,
					})
				}
			}
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(t.Box)

	prevQuery := t.findQuery
	t.findQuery = q
	t.findMatches = matches
	if len(matches) == 0 {
		t.findActive = -1
		s.dirtyFrame = true
		return FindResult{Query: q, Count: 0, Active: 0}
	}
	if prevQuery != q || t.findActive < 0 || t.findActive >= len(matches) {
		t.findActive = 0
	} else if step != 0 {
		t.findActive = (t.findActive + step) % len(matches)
		if t.findActive < 0 {
			t.findActive += len(matches)
		}
	}
	m := matches[t.findActive]
	targetY := m.Y - float64(s.cssH)/3.0
	if targetY < 0 {
		targetY = 0
	}
	maxScroll := math.Max(0, t.DocH-float64(s.cssH)/s.effectiveZoom())
	if targetY > maxScroll {
		targetY = maxScroll
	}
	t.ScrollY = targetY
	s.dirtyFrame = true
	return FindResult{Query: q, Count: len(matches), Active: t.findActive + 1}
}

func (s *Session) paintFindHighlights(view *image.NRGBA, t *Tab, paintScale float64) {
	if t == nil || len(t.findMatches) == 0 {
		return
	}
	yellow := color.NRGBA{R: 253, G: 224, B: 71, A: 145}
	orange := color.NRGBA{R: 251, G: 146, B: 60, A: 195}
	for i, m := range t.findMatches {
		col := yellow
		if i == t.findActive {
			col = orange
		}
		skia.FillRect(view, m.X*paintScale, m.Y*paintScale, m.W*paintScale, m.H*paintScale, col)
	}
}

// ToggleBookmark adds or removes the active tab's URL in persistent bookmarks.
func (s *Session) ToggleBookmark() bool {
	t := s.ActiveTab()
	if t == nil || s.store == nil {
		return false
	}
	u := t.url()
	if u == "" || strings.HasPrefix(u, "about:") {
		return false
	}
	if s.store.IsBookmarked(s.ctx, u) {
		_ = s.store.DeleteBookmark(s.ctx, u)
		s.dirtyState = true
		return false
	}
	_ = s.store.SetBookmark(s.ctx, u, t.title())
	s.dirtyState = true
	return true
}

// ListBookmarks returns all saved bookmarks from the profile store.
func (s *Session) ListBookmarks() []store.Bookmark {
	if s.store == nil {
		return nil
	}
	list, _ := s.store.ListBookmarks(s.ctx)
	return list
}

// AutofillSuggestions returns matching non-secret autofill suggestions for the
// currently focused form input in the active tab.
func (s *Session) AutofillSuggestions() []store.AutofillEntry {
	t := s.ActiveTab()
	if t == nil || t.Focused == nil || s.store == nil {
		return nil
	}
	n := t.Focused
	if n.Tag != "input" && n.Tag != "textarea" {
		return nil
	}
	inType := strings.ToLower(strings.TrimSpace(n.Get("type")))
	if inType == "password" || inType == "hidden" || inType == "checkbox" || inType == "radio" {
		return nil
	}
	prefix := n.Get("value")
	// Try autocomplete tokens, name, id, aria-label/placeholder hints, and semantic aliases.
	var keys []string
	for _, tok := range strings.Fields(strings.ToLower(n.Get("autocomplete"))) {
		if tok != "" && tok != "off" && tok != "on" && tok != "webauthn" {
			keys = append(keys, tok)
		}
	}
	keys = append(keys, n.Get("name"), n.Get("id"))
	if inType == "email" {
		keys = append(keys, "email", "username")
	} else if inType == "tel" {
		keys = append(keys, "tel", "phone")
	}
	// Add semantic aliases (e.g. Google Sign-In uses name="identifier" autocomplete="username webauthn").
	combined := strings.ToLower(strings.Join(keys, " ") + " " + n.Get("aria-label") + " " + n.Get("placeholder"))
	if strings.Contains(combined, "email") || strings.Contains(combined, "username") || strings.Contains(combined, "identifier") || strings.Contains(combined, "login") {
		keys = append(keys, "email", "username")
	}
	if strings.Contains(combined, "phone") || strings.Contains(combined, "tel") {
		keys = append(keys, "tel", "phone")
	}
	if strings.Contains(combined, "name") && !strings.Contains(combined, "username") {
		keys = append(keys, "name", "full_name")
	}
	seen := map[string]bool{}
	var out []store.AutofillEntry
	for _, k := range keys {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" || k == "off" || k == "on" {
			continue
		}
		res, err := s.store.AutofillSuggest(s.ctx, k, prefix, 6)
		if err != nil {
			continue
		}
		for _, e := range res {
			if !seen[e.Value] {
				seen[e.Value] = true
				out = append(out, e)
				if len(out) >= 6 {
					return out
				}
			}
		}
	}
	return out
}

// ApplyAutofill fills the active tab's focused input with value and dispatches JS input/change events.
func (s *Session) ApplyAutofill(value string) bool {
	t := s.ActiveTab()
	if t == nil || t.Focused == nil {
		return false
	}
	n := t.Focused
	n.SetAttr("value", value)
	if t.Page != nil && t.Page.Runtime != nil && t.Page.JSDOM != nil {
		id := t.Page.JSDOM.ID(n)
		_ = t.Page.Eval(fmt.Sprintf(`(function(){
			const el = __wrap(%d);
			if (!el) return;
			el.value = %q;
			el.dispatchEvent(new Event("input", { bubbles: true }));
			el.dispatchEvent(new Event("change", { bubbles: true }));
		})();`, id, value), "autofill")
		s.refreshTabLayout(t)
	} else {
		s.dirtyFrame = true
	}
	return true
}

// CopyText returns the best copyable text for Cmd+C: focused input value,
// hovered link URL, active Find-in-Page match text, or the active tab's URL.
func (s *Session) CopyText() string {
	t := s.ActiveTab()
	if t == nil {
		return ""
	}
	if t.Focused != nil && (t.Focused.Tag == "input" || t.Focused.Tag == "textarea") {
		if !strings.EqualFold(t.Focused.Get("type"), "password") {
			if v := t.Focused.Get("value"); v != "" {
				return v
			}
		}
	}
	if s.hoverURL != "" {
		return s.hoverURL
	}
	if t.findActive >= 0 && t.findActive < len(t.findMatches) {
		return t.findMatches[t.findActive].Text
	}
	return t.url()
}

// ToggleDarkMode flips @media (prefers-color-scheme: dark|light) and re-styles the active tab.
func (s *Session) ToggleDarkMode() bool {
	next := !css.DarkMode()
	css.SetDarkMode(next)
	if t := s.ActiveTab(); t != nil && t.Page != nil {
		t.Page.InvalidateSheets()
		s.refreshTabLayout(t)
	}
	s.dirtyState = true
	s.dirtyFrame = true
	return next
}

// ToggleAdBlock flips the built-in coregex tracker/ad blocker on the Session's Fetcher.
func (s *Session) ToggleAdBlock() bool {
	if s.fetcher == nil {
		return false
	}
	s.fetcher.BlockTrackers = !s.fetcher.BlockTrackers
	s.dirtyState = true
	return s.fetcher.BlockTrackers
}

// UserAgent returns the effective User-Agent reported to servers by this Session.
func (s *Session) UserAgent() string {
	if s.fetcher == nil {
		return fetch.SafariUserAgent
	}
	return s.fetcher.GetUserAgent()
}

// SetUserAgent updates the User-Agent reported to servers for subsequent HTTP
// requests, WebSockets, and navigator.userAgent, persisting it to the profile
// store when present. Preset names (e.g. "chrome", "safari", "firefox",
// "iphone", "chromiumgo") are resolved automatically. Passing "" or "default"
// resets to ChromiumGoUserAgent and clears any stored override.
func (s *Session) SetUserAgent(ua string) string {
	trimmed := strings.TrimSpace(ua)
	reset := trimmed == "" || strings.EqualFold(trimmed, "default")
	var resolved string
	if reset {
		resolved = fetch.SafariUserAgent
		if s.store != nil {
			_ = s.store.Delete(s.ctx, "user_agent")
		}
	} else {
		resolved = fetch.ResolveUserAgent(trimmed)
		if s.store != nil {
			_ = s.store.Set(s.ctx, "user_agent", resolved)
		}
	}
	if s.fetcher != nil {
		resolved = s.fetcher.SetUserAgent(resolved)
	}
	s.dirtyState = true
	return resolved
}

// ToggleReaderMode switches the active tab between its original page and a
// distraction-free Reader Mode view extracted from <article>/<main> content.
func (s *Session) ToggleReaderMode() bool {
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Doc == nil {
		return false
	}
	if t.readerOrigPage != nil {
		t.Page = t.readerOrigPage
		t.readerOrigPage = nil
		t.readerActive = false
		s.refreshTabLayout(t)
		s.dirtyState = true
		return false
	}
	readerHTML := buildReaderHTML(t.Page.Title, t.url(), t.Page.Doc)
	rp, err := content.LoadHTMLWithOptions(s.ctx, t.url(), readerHTML, content.Options{NoJS: true})
	if err != nil {
		return false
	}
	t.readerOrigPage = t.Page
	t.Page = rp
	t.readerActive = true
	t.ScrollY = 0
	s.refreshTabLayout(t)
	s.dirtyState = true
	return true
}

func buildReaderHTML(title, rawURL string, doc *dom.Node) string {
	root := doc.First("article")
	if root == nil {
		root = doc.First("main")
	}
	if root == nil {
		root = doc.First("body")
	}
	var b strings.Builder
	bg, fg, muted := "#faf9f6", "#1c1917", "#57534e"
	if css.DarkMode() {
		bg, fg, muted = "#141414", "#e7e5e4", "#a8a29e"
	}
	fmt.Fprintf(&b, `<!doctype html><html><head><title>%s</title><style>
		body { margin: 0; padding: 40px 24px 80px; background: %s; color: %s; font-family: Georgia, serif; line-height: 1.7; }
		.reader { max-width: 680px; margin: 0 auto; }
		.meta { color: %s; font-size: 13px; margin-bottom: 24px; }
		h1 { font-size: 32px; line-height: 1.25; margin: 0 0 12px; }
		h2 { font-size: 22px; margin: 28px 0 10px; }
		h3 { font-size: 18px; margin: 20px 0 8px; }
		p { font-size: 18px; margin: 0 0 16px; }
		blockquote { border-left: 3px solid %s; padding-left: 16px; color: %s; margin: 16px 0; }
	</style></head><body><div class="reader"><h1>%s</h1><div class="meta">Reader Mode · %s</div>`,
		html.EscapeString(title), bg, fg, muted, muted, muted, html.EscapeString(title), html.EscapeString(rawURL))
	if root != nil {
		root.Walk(func(n *dom.Node) {
			if n.Type != dom.TypeElement {
				return
			}
			switch n.Tag {
			case "h2", "h3", "p", "blockquote":
				txt := strings.TrimSpace(n.TextContent())
				if len(txt) < 2 {
					return
				}
				fmt.Fprintf(&b, "<%s>%s</%s>", n.Tag, html.EscapeString(txt), n.Tag)
			}
		})
	}
	b.WriteString(`</div></body></html>`)
	return b.String()
}
