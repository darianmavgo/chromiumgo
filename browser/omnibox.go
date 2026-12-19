package browser

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/store"
)

//go:embed logo.png
var brandLogoPNG []byte

var brandLogoDataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(brandLogoPNG)

// DefaultSearchTemplate is the search engine URL template (%s is replaced by
// the URL-escaped query) used when omnibox input is not a URL or local path.
const DefaultSearchTemplate = "https://duckduckgo.com/html/?q=%s"

// Built-in browser URLs handled locally without network access.
const (
	URLNewTab    = "chromiumgo://newtab"
	URLHistory   = "chromiumgo://history"
	URLDownloads = "chromiumgo://downloads"
	URLAbout     = "chromiumgo://about"
)

// OmniboxSuggestion is one autocomplete item returned by the omnibox.
type OmniboxSuggestion struct {
	Kind  string `json:"kind"`            // "url", "search", "history", "tab", "builtin"
	Title string `json:"title"`           // display title
	URL   string `json:"url"`             // target URL to navigate to
	Input string `json:"input"`           // text to fill or submit
	TabID int    `json:"tab_id,omitempty"` // non-zero when kind == "tab"
}

// HistoryRecord tracks a visited URL for omnibox autocomplete and chromiumgo://history.
type HistoryRecord struct {
	URL        string `json:"url"`
	Title      string `json:"title"`
	Visits     int    `json:"visits"`
	LastVisit  int64  `json:"last_visit"` // unix seconds
}

// ResolveOmnibox turns raw omnibox text into a navigable URL. It distinguishes:
//   - explicit schemes (https://, http://, file://, chromiumgo://, about:, data:)
//   - existing local files
//   - hostnames and localhost[:port] shortcuts
//   - search queries (routed through searchTemplate)
func ResolveOmnibox(raw, searchTemplate string) (target string, isSearch bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return URLNewTab, false
	}
	low := strings.ToLower(s)
	for _, prefix := range []string{"http://", "https://", "file://", "chromiumgo://", "about:", "data:"} {
		if strings.HasPrefix(low, prefix) {
			return s, false
		}
	}
	// Check if s refers to an existing local file.
	if !strings.ContainsAny(s, "\r\n") {
		if abs, err := filepath.Abs(s); err == nil {
			if st, err := os.Stat(abs); err == nil && !st.IsDir() {
				u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
				return u.String(), false
			}
		}
	}
	// Hostname / IP / localhost with no spaces.
	if !strings.ContainsAny(s, " \t\r\n") {
		if strings.HasPrefix(low, "localhost") && (len(s) == 9 || s[9] == ':' || s[9] == '/') {
			return "http://" + s, false
		}
		if looksLikeHost(s) {
			return "https://" + s, false
		}
	}
	if searchTemplate == "" {
		searchTemplate = DefaultSearchTemplate
	}
	return fmt.Sprintf(searchTemplate, url.QueryEscape(s)), true
}

func looksLikeHost(s string) bool {
	host := s
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	if host == "" || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	dot := strings.LastIndexByte(host, '.')
	if dot < 0 {
		return false
	}
	tld := host[dot+1:]
	if len(tld) < 2 || len(tld) > 24 {
		return false
	}
	for _, r := range tld {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

// historyLog stores visited pages in memory and optionally persists them to store.Store.
type historyLog struct {
	store   *store.Store
	records map[string]*HistoryRecord
}

const historyStoreFile = "browser_history.json"

func newHistoryLog(ctx context.Context, st *store.Store) *historyLog {
	h := &historyLog{store: st, records: map[string]*HistoryRecord{}}
	if st != nil {
		if b, ok, err := st.GetFile(ctx, historyStoreFile); err == nil && ok {
			var list []HistoryRecord
			if json.Unmarshal(b, &list) == nil {
				for i := range list {
					rec := list[i]
					h.records[rec.URL] = &rec
				}
			}
		}
	}
	return h
}

func (h *historyLog) record(ctx context.Context, rawURL, title string) {
	if rawURL == "" || strings.HasPrefix(rawURL, "chromiumgo://") || strings.HasPrefix(rawURL, "about:") {
		return
	}
	now := time.Now().Unix()
	rec, ok := h.records[rawURL]
	if !ok {
		rec = &HistoryRecord{URL: rawURL}
		h.records[rawURL] = rec
	}
	if title != "" {
		rec.Title = title
	}
	rec.Visits++
	rec.LastVisit = now
	h.persist(ctx)
}

func (h *historyLog) list() []HistoryRecord {
	out := make([]HistoryRecord, 0, len(h.records))
	for _, r := range h.records {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastVisit != out[j].LastVisit {
			return out[i].LastVisit > out[j].LastVisit
		}
		return out[i].Visits > out[j].Visits
	})
	return out
}

func (h *historyLog) persist(ctx context.Context) {
	if h.store == nil {
		return
	}
	list := h.list()
	if len(list) > 500 {
		list = list[:500]
	}
	if b, err := json.Marshal(list); err == nil {
		_ = h.store.PutFile(ctx, historyStoreFile, b)
	}
}

var builtinQuickSites = []struct {
	Title string
	URL   string
}{
	{"Google Meet", "https://meet.google.com/abc-defg-hij"},
	{"Hacker News", "https://news.ycombinator.com/"},
	{"Wikipedia", "https://en.wikipedia.org/wiki/Main_Page"},
	{"Example.com", "https://example.com/"},
	{"History", URLHistory},
	{"Downloads", URLDownloads},
	{"About ChromiumGo", URLAbout},
}

// buildBuiltinHTML renders internal chromiumgo:// pages locally.
func buildBuiltinHTML(u string, hist []HistoryRecord, downloads []store.DownloadEntry, userAgent string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(u)) {
	case URLNewTab, "about:blank":
		var recent strings.Builder
		limit := min(len(hist), 8)
		if limit == 0 {
			recent.WriteString(`<p class="muted">No browsing history yet. Type a URL or search query in the omnibox above.</p>`)
		} else {
			recent.WriteString(`<div class="grid">`)
			for i := 0; i < limit; i++ {
				t := hist[i].Title
				if t == "" {
					t = hist[i].URL
				}
				fmt.Fprintf(&recent, `<div class="card"><a href="%s">%s</a><div class="url">%s</div></div>`,
					html.EscapeString(hist[i].URL), html.EscapeString(t), html.EscapeString(hist[i].URL))
			}
			recent.WriteString(`</div>`)
		}
		var links strings.Builder
		for _, q := range builtinQuickSites {
			fmt.Fprintf(&links, `<a class="pill" href="%s">%s</a> `, html.EscapeString(q.URL), html.EscapeString(q.Title))
		}
		return fmt.Sprintf(`<!doctype html><html><head><title>New Tab</title><style>
body { font-family: sans-serif; background: #0f172a; color: #e2e8f0; margin: 0; padding: 48px 32px; }
.wrap { max-width: 780px; margin: 0 auto; }
.hero { display: flex; align-items: center; gap: 20px; margin: 0 0 28px 0; }
.logo { width: 104px; height: 104px; display: block; }
h1 { font-size: 32px; color: #f8fafc; margin: 0 0 6px 0; }
.sub { color: #94a3b8; margin: 0; font-size: 15px; }
h2 { font-size: 15px; color: #94a3b8; margin: 24px 0 12px 0; }
.pills { display: flex; flex-wrap: wrap; gap: 10px; margin-bottom: 24px; }
.pill { display: inline-block; padding: 8px 14px; background: #1e293b; color: #7dd3fc; border: 1px solid #334155; border-radius: 6px; }
.card { display: block; padding: 12px 14px; margin: 0 0 8px 0; background: #1e293b; border: 1px solid #334155; border-radius: 6px; }
.card a { color: #93c5fd; font-weight: bold; }
.url { color: #94a3b8; font-size: 12px; margin-top: 4px; }
.muted { color: #64748b; }
</style></head><body><div class="wrap">
<div class="hero">
<img class="logo" src="%s" width="104" height="104" alt="ChromiumGo">
<div><h1>ChromiumGo</h1>
<p class="sub">Pure-Go browser engine + native OS UI over GoDeep Protobuf / UILink IPC.</p></div>
</div>
<h2>Quick Launch</h2>
<div class="pills">%s</div>
<h2>Recent History</h2>
%s
</div></body></html>`, brandLogoDataURI, links.String(), recent.String()), true

	case URLDownloads:
		var rows strings.Builder
		if len(downloads) == 0 {
			rows.WriteString(`<p>No downloads yet.</p>`)
		} else {
			for _, d := range downloads {
				fmt.Fprintf(&rows, `<div class="row"><strong>%s</strong> <span class="meta">(%d bytes · %s)</span><div class="meta">%s — %s</div></div>`,
					html.EscapeString(d.Filename), d.Bytes, html.EscapeString(d.Status), html.EscapeString(d.SavePath), html.EscapeString(d.URL))
			}
		}
		return fmt.Sprintf(`<!doctype html><html><head><title>Downloads</title><style>
body { font-family: sans-serif; background: #ffffff; color: #202124; margin: 32px; }
h1 { font-size: 24px; margin: 0 0 16px 0; }
.row { display: block; padding: 10px 0; border-bottom: 1px solid #e5e7eb; }
.meta { color: #5f6368; font-size: 12px; }
</style></head><body><h1>Downloads</h1>%s</body></html>`, rows.String()), true

	case URLHistory:
		var rows strings.Builder
		if len(hist) == 0 {
			rows.WriteString(`<p>No pages visited yet.</p>`)
		} else {
			for _, h := range hist {
				t := h.Title
				if t == "" {
					t = h.URL
				}
				fmt.Fprintf(&rows, `<div class="row"><a href="%s">%s</a> <span class="meta">(%d visits) — %s</span></div>`,
					html.EscapeString(h.URL), html.EscapeString(t), h.Visits, html.EscapeString(h.URL))
			}
		}
		return fmt.Sprintf(`<!doctype html><html><head><title>History</title><style>
body { font-family: sans-serif; background: #ffffff; color: #202124; margin: 32px; }
h1 { font-size: 24px; margin: 0 0 16px 0; }
.row { display: block; padding: 8px 0; border-bottom: 1px solid #e5e7eb; }
.meta { color: #5f6368; font-size: 12px; }
</style></head><body><h1>Browsing History</h1>%s</body></html>`, rows.String()), true

	case URLAbout:
		commitLine := ""
		if c := currentBuildCommit(); c != "" {
			commitLine = fmt.Sprintf(`<p class="meta">Build commit: <code>%s</code></p>`, html.EscapeString(c))
		}
		uaLine := ""
		if userAgent != "" {
			uaLine = fmt.Sprintf(`<p class="meta">User-Agent: <code>%s</code></p>`, html.EscapeString(userAgent))
		}
		return fmt.Sprintf(`<!doctype html><html><head><title>About ChromiumGo</title><style>
body { font-family: sans-serif; background: #f8fafc; color: #0f172a; margin: 36px; }
.box { max-width: 680px; background: #ffffff; padding: 24px; border: 1px solid #cbd5e1; border-radius: 10px; }
.hero { display: flex; align-items: center; gap: 18px; margin-bottom: 14px; }
.logo { width: 88px; height: 88px; display: block; }
h1 { margin: 0 0 4px 0; }
.meta { color: #475569; font-size: 13px; margin: 4px 0 0 0; }
code { background: #f1f5f9; padding: 2px 5px; border-radius: 4px; }
</style></head><body><div class="box">
<div class="hero">
<img class="logo" src="%s" width="88" height="88" alt="ChromiumGo">
<div><h1>ChromiumGo</h1>%s</div>
</div>
%s
<p>Pure-Go browser engine (<code>CGO_ENABLED=0</code>) with QuickJS ES2023, wazero WebAssembly, Blink-shaped DOM/CSS/Layout/Paint, SQLite profile/cache, and GoDeep-style <code>AF_UNIX</code> UILink IPC to a native macOS SwiftUI/AppKit shell.</p>
<p><a href="chromiumgo://newtab">New Tab</a> · <a href="chromiumgo://history">History</a></p>
</div></body></html>`, brandLogoDataURI, commitLine, uaLine), true
	}
	return "", false
}
