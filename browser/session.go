package browser

import (
	"context"
	"fmt"
	"image"
	"math"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/skia"
	"github.com/darianmavgo/chromiumgo/store"
)

// TabInfo is the JSON-serializable summary of one browser tab sent to native UIs.
type TabInfo struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	URL           string  `json:"url"`
	Loading       bool    `json:"loading"`
	CanGoBack     bool    `json:"can_go_back"`
	CanGoForward  bool    `json:"can_go_forward"`
	ScrollY       float64 `json:"scroll_y"`
	DocHeight     float64 `json:"doc_height"`
	DevToolsRev   uint64  `json:"devtools_rev,omitempty"`
	ConsoleErrors int     `json:"console_errors,omitempty"`
	NetworkErrors int     `json:"network_errors,omitempty"`
}

// StateSnapshot is the complete browser chrome state pushed to native UIs over IPC.
type StateSnapshot struct {
	Tabs        []TabInfo `json:"tabs"`
	ActiveTabID int       `json:"active_tab_id"`
	HoverURL    string    `json:"hover_url,omitempty"`
	Cursor      string    `json:"cursor"` // "default", "pointer", "text"
	ViewportW   int       `json:"viewport_w"`
	ViewportH   int       `json:"viewport_h"`
	Scale       float64   `json:"scale"`
	Zoom         float64          `json:"zoom,omitempty"`
	BuildCommit  string           `json:"build_commit,omitempty"`
	IsBookmarked bool             `json:"is_bookmarked,omitempty"`
	DarkMode     bool             `json:"dark_mode,omitempty"`
	ReaderMode   bool             `json:"reader_mode,omitempty"`
	AdBlock      bool             `json:"ad_block,omitempty"`
	BlockedCount int64            `json:"blocked_count,omitempty"`
	UserAgent    string           `json:"user_agent,omitempty"`
	Bookmarks    []store.Bookmark `json:"bookmarks,omitempty"`
}

// BuildCommit can be overridden at link time via:
//   -ldflags "-X github.com/darianmavgo/chromiumgo/browser.BuildCommit=<sha>"
// When unset, currentBuildCommit falls back to Go's embedded VCS revision.
var BuildCommit string

func currentBuildCommit() string {
	if BuildCommit != "" {
		return BuildCommit
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if rev != "" && dirty {
		rev += "+"
	}
	return rev
}

// TabLoadResult is an async page load completion belonging to a specific tab.
type TabLoadResult struct {
	TabID   int
	Gen     int
	Kind    loadKind
	Request string
	Page    *content.Page
	Box     *layout.Box
	Width   float64
	Err     error
}

// Tab holds one tab's page, layout, history, scroll offset, and in-flight load.
type Tab struct {
	ID      int
	Page    *content.Page
	Box     *layout.Box
	BoxW    float64
	DocH    float64
	ScrollY float64
	Focused *dom.Node

	History []Entry
	HPos    int

	Gen             int
	Cancel          context.CancelFunc
	Loading         bool
	Pending         Entry
	PendKnd         loadKind
	lastDevToolsRev uint64
	findQuery       string
	findMatches     []FindMatch
	findActive      int
	readerOrigPage  *content.Page
	readerActive    bool
}

func (t *Tab) url() string {
	if t.Loading && t.Pending.URL != "" {
		return t.Pending.URL
	}
	if t.HPos >= 0 && t.HPos < len(t.History) {
		return t.History[t.HPos].URL
	}
	return ""
}

func (t *Tab) title() string {
	if t.Page != nil && t.Page.Title != "" {
		return t.Page.Title
	}
	if u := t.url(); u != "" {
		return u
	}
	return "New Tab"
}

func (t *Tab) canGoBack() bool    { return t.HPos > 0 }
func (t *Tab) canGoForward() bool { return t.HPos >= 0 && t.HPos < len(t.History)-1 }

func (t *Tab) info() TabInfo {
	var rev uint64
	var cErrs, nErrs int
	if t.Page != nil {
		rev, cErrs, nErrs = t.Page.TelemetrySummary()
		t.lastDevToolsRev = rev
	}
	return TabInfo{
		ID:            t.ID,
		Title:         t.title(),
		URL:           t.url(),
		Loading:       t.Loading,
		CanGoBack:     t.canGoBack(),
		CanGoForward:  t.canGoForward(),
		ScrollY:       t.ScrollY,
		DocHeight:     t.DocH,
		DevToolsRev:   rev,
		ConsoleErrors: cErrs,
		NetworkErrors: nErrs,
	}
}

// Session is a multi-tab browser controller with an Omnibox, persistent
// history, JS/link interaction, and page-only viewport rendering designed to
// drive a native UI process (macOS Swift/AppKit via UILink IPC).
//
// A Session is owned by one goroutine; loads run on worker goroutines and
// report back on Loads().
type Session struct {
	ctx            context.Context
	fetcher        *fetch.Fetcher
	store          *store.Store
	history        *historyLog
	searchTemplate string
	fonts          *skia.Fonts

	cssW, cssH int
	dw, dh     int
	scale      float64
	zoom       float64
	frameBuf   *image.NRGBA

	tabs       []*Tab
	closedTabs []string
	active     int // index in tabs
	nextID   int
	loads    chan TabLoadResult
	hoverURL string
	cursor   string

	dirtyFrame bool
	dirtyState bool

	// Go launches background loads (defaults to `go fn()`).
	Go func(func())
}

// NewSession creates a multi-tab browser session sized for a native page
// viewport of cssW×cssH CSS pixels at the given Retina/HiDPI scale.
func NewSession(ctx context.Context, f *fetch.Fetcher, st *store.Store, cssW, cssH int, scale float64) *Session {
	if f == nil {
		f = fetch.New()
	}
	if scale <= 0 {
		scale = 1
	}
	if cssW < 100 {
		cssW = 1024
	}
	if cssH < 100 {
		cssH = 700
	}
	searchTmpl := DefaultSearchTemplate
	if st != nil {
		if v, ok, err := st.Get(ctx, "search_engine"); err == nil && ok && strings.Contains(v, "%s") {
			searchTmpl = v
		}
	}
	s := &Session{
		ctx:            ctx,
		fetcher:        f,
		store:          st,
		history:        newHistoryLog(ctx, st),
		searchTemplate: searchTmpl,
		fonts:          skia.NewFonts(),
		cssW:           cssW,
		cssH:           cssH,
		dw:             max(int(math.Round(float64(cssW)*scale)), 1),
		dh:             max(int(math.Round(float64(cssH)*scale)), 1),
		scale:          scale,
		zoom:           1.0,
		loads:          make(chan TabLoadResult, 16),
		cursor:         "default",
		dirtyFrame:     true,
		dirtyState:     true,
		Go:             func(fn func()) { go fn() },
	}
	return s
}

// Loads delivers completed async page loads to be passed to Finish.
func (s *Session) Loads() <-chan TabLoadResult { return s.loads }

// DirtyFrame reports whether PageFrame() needs to be re-rendered.
func (s *Session) DirtyFrame() bool { return s.dirtyFrame }

// DirtyState reports whether StateSnapshot() changed since the last call to Snapshot().
func (s *Session) DirtyState() bool { return s.dirtyState }

// ActiveTab returns the currently active tab (or nil if none exist).
func (s *Session) ActiveTab() *Tab {
	if s.active < 0 || s.active >= len(s.tabs) {
		return nil
	}
	return s.tabs[s.active]
}

// TabByID looks up a tab by ID (0 resolves to the active tab).
func (s *Session) TabByID(id int) *Tab {
	if id == 0 {
		return s.ActiveTab()
	}
	for _, t := range s.tabs {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// NewTab opens a new tab (defaulting to chromiumgo://newtab when rawInput is empty).
func (s *Session) NewTab(rawInput string, activate bool) *Tab {
	s.nextID++
	t := &Tab{ID: s.nextID, HPos: -1}
	s.tabs = append(s.tabs, t)
	if activate || len(s.tabs) == 1 {
		s.active = len(s.tabs) - 1
		s.hoverURL = ""
		s.cursor = "default"
		s.dirtyFrame = true
	}
	s.dirtyState = true
	if strings.TrimSpace(rawInput) == "" {
		rawInput = URLNewTab
	}
	s.NavigateTab(t.ID, rawInput)
	return t
}

// CloseTab closes tabID. If the last tab is closed, a fresh New Tab opens.
func (s *Session) CloseTab(tabID int) bool {
	idx := -1
	for i, t := range s.tabs {
		if t.ID == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	t := s.tabs[idx]
	if u := t.url(); u != "" && u != URLNewTab {
		s.closedTabs = append(s.closedTabs, u)
		if len(s.closedTabs) > 25 {
			s.closedTabs = s.closedTabs[len(s.closedTabs)-25:]
		}
	}
	s.stopTab(t)
	if t.Page != nil {
		_ = t.Page.Close()
		t.Page = nil
	}
	s.tabs = append(s.tabs[:idx], s.tabs[idx+1:]...)
	if len(s.tabs) == 0 {
		s.active = -1
		s.NewTab(URLNewTab, true)
		return true
	}
	if s.active >= len(s.tabs) {
		s.active = len(s.tabs) - 1
	} else if idx < s.active {
		s.active--
	}
	s.hoverURL = ""
	s.cursor = "default"
	s.dirtyFrame = true
	s.dirtyState = true
	return true
}

// SelectTab switches focus to tabID.
func (s *Session) SelectTab(tabID int) bool {
	for i, t := range s.tabs {
		if t.ID == tabID {
			if s.active != i {
				s.active = i
				s.hoverURL = ""
				s.cursor = "default"
				s.relayoutTab(t)
				s.dirtyFrame = true
				s.dirtyState = true
			}
			return true
		}
	}
	return false
}

// SelectTabIndex selects the 0-based tab index (for Cmd+1..9).
func (s *Session) SelectTabIndex(idx int) bool {
	if idx < 0 || idx >= len(s.tabs) {
		return false
	}
	return s.SelectTab(s.tabs[idx].ID)
}

// NextTab cycles to the next tab.
func (s *Session) NextTab() {
	if len(s.tabs) <= 1 {
		return
	}
	s.SelectTabIndex((s.active + 1) % len(s.tabs))
}

// PrevTab cycles to the previous tab.
func (s *Session) PrevTab() {
	if len(s.tabs) <= 1 {
		return
	}
	s.SelectTabIndex((s.active - 1 + len(s.tabs)) % len(s.tabs))
}

// ReopenClosedTab reopens the most recently closed tab (Cmd+Shift+T).
func (s *Session) ReopenClosedTab() *Tab {
	if len(s.closedTabs) == 0 {
		return nil
	}
	u := s.closedTabs[len(s.closedTabs)-1]
	s.closedTabs = s.closedTabs[:len(s.closedTabs)-1]
	return s.NewTab(u, true)
}

// DuplicateTab opens a new active tab at the same URL as tabID (0 = active).
func (s *Session) DuplicateTab(tabID int) *Tab {
	t := s.TabByID(tabID)
	if t == nil {
		return nil
	}
	return s.NewTab(t.url(), true)
}

var chromeZoomLevels = []float64{
	0.25, 0.33, 0.50, 0.67, 0.75, 0.80, 0.90,
	1.00, 1.10, 1.25, 1.50, 1.75, 2.00, 2.50, 3.00, 4.00, 5.00,
}

func (s *Session) effectiveZoom() float64 {
	if s.zoom <= 0 {
		return 1.0
	}
	return s.zoom
}

func (s *Session) layoutW() float64 {
	return float64(s.cssW) / s.effectiveZoom()
}

func (s *Session) layoutH() float64 {
	return float64(s.cssH) / s.effectiveZoom()
}

// Zoom returns the current page zoom factor (1.0 = 100%).
func (s *Session) Zoom() float64 { return s.effectiveZoom() }

func (s *Session) setZoom(z float64) float64 {
	if z < chromeZoomLevels[0] {
		z = chromeZoomLevels[0]
	}
	if z > chromeZoomLevels[len(chromeZoomLevels)-1] {
		z = chromeZoomLevels[len(chromeZoomLevels)-1]
	}
	if math.Abs(z-s.effectiveZoom()) < 0.0001 {
		return s.effectiveZoom()
	}
	s.zoom = z
	if t := s.ActiveTab(); t != nil {
		s.relayoutTab(t)
	}
	s.dirtyFrame = true
	s.dirtyState = true
	return s.zoom
}

// ZoomIn steps page zoom up to the next Chrome zoom level (Cmd++ / Cmd+=).
func (s *Session) ZoomIn() float64 {
	cur := s.effectiveZoom()
	for _, lvl := range chromeZoomLevels {
		if lvl > cur+0.001 {
			return s.setZoom(lvl)
		}
	}
	return s.setZoom(chromeZoomLevels[len(chromeZoomLevels)-1])
}

// ZoomOut steps page zoom down to the previous Chrome zoom level (Cmd+-).
func (s *Session) ZoomOut() float64 {
	cur := s.effectiveZoom()
	for i := len(chromeZoomLevels) - 1; i >= 0; i-- {
		if chromeZoomLevels[i] < cur-0.001 {
			return s.setZoom(chromeZoomLevels[i])
		}
	}
	return s.setZoom(chromeZoomLevels[0])
}

// ZoomReset resets page zoom to 100% (Cmd+0).
func (s *Session) ZoomReset() float64 {
	return s.setZoom(1.0)
}

// NavigateTab resolves rawInput through the Omnibox and loads it in tabID (0 = active).
func (s *Session) NavigateTab(tabID int, rawInput string) {
	t := s.TabByID(tabID)
	if t == nil {
		t = s.NewTab(rawInput, true)
		return
	}
	resolved, _ := ResolveOmnibox(rawInput, s.searchTemplate)
	s.startTab(t, Entry{URL: resolved}, loadNew)
}

// Back moves tabID one step back in its session history.
func (s *Session) Back(tabID int) {
	t := s.TabByID(tabID)
	if t != nil && t.canGoBack() {
		s.saveTabScroll(t)
		s.startTab(t, t.History[t.HPos-1], loadHistory)
	}
}

// Forward moves tabID one step forward in its session history.
func (s *Session) Forward(tabID int) {
	t := s.TabByID(tabID)
	if t != nil && t.canGoForward() {
		s.saveTabScroll(t)
		s.startTab(t, t.History[t.HPos+1], loadHistory)
	}
}

// Reload reloads the active entry in tabID.
func (s *Session) Reload(tabID int) {
	t := s.TabByID(tabID)
	if t != nil && t.HPos >= 0 {
		s.saveTabScroll(t)
		s.startTab(t, t.History[t.HPos], loadReload)
	}
}

// Stop cancels any in-flight load in tabID.
func (s *Session) Stop(tabID int) {
	if t := s.TabByID(tabID); t != nil {
		s.stopTab(t)
	}
}

func (s *Session) stopTab(t *Tab) {
	if t.Cancel != nil {
		t.Cancel()
		t.Cancel = nil
	}
	if t.Loading {
		t.Loading = false
		t.Gen++
		s.dirtyState = true
		if t == s.ActiveTab() {
			s.dirtyFrame = true
		}
	}
}

func (s *Session) saveTabScroll(t *Tab) {
	if t.HPos >= 0 && t.HPos < len(t.History) {
		t.History[t.HPos].ScrollY = t.ScrollY
	}
}

func (s *Session) startTab(t *Tab, e Entry, kind loadKind) {
	s.stopTab(t)
	t.Gen++
	gen := t.Gen
	ctx, cancel := context.WithCancel(s.ctx)
	t.Cancel = cancel
	t.Loading = true
	t.Pending, t.PendKnd = e, kind
	s.dirtyState = true

	width := s.layoutW()
	height := s.layoutH()
	f := s.fetcher
	st := s.store
	histCopy := s.history.list()

	ua := s.UserAgent()
	var dlCopy []store.DownloadEntry
	if st != nil && strings.EqualFold(strings.TrimSpace(e.URL), URLDownloads) {
		dlCopy, _ = st.ListDownloads(s.ctx, 100)
	}
	s.Go(func() {
		r := TabLoadResult{TabID: t.ID, Gen: gen, Kind: kind, Request: e.URL, Width: width}
		if markup, ok := buildBuiltinHTML(e.URL, histCopy, dlCopy, ua); ok {
			r.Page, r.Err = content.LoadHTMLWithOptions(ctx, e.URL, markup, content.Options{
				ViewportWidth:  width,
				ViewportHeight: height,
				Fetcher:        f,
				Store:          st,
				WallClock:      true,
			})
		} else {
			r.Page, r.Err = content.LoadWithOptions(ctx, e.URL, content.Options{
				ViewportWidth:  width,
				ViewportHeight: height,
				Fetcher:        f,
				Store:          st,
				WallClock:      true,
			})
		}
		if r.Err != nil && ctx.Err() == nil {
			r.Page, r.Err = errorPage(ctx, e.URL, r.Err, f)
		}
		if r.Err == nil && r.Page != nil {
			r.Box = r.Page.Layout(width)
		}
		select {
		case s.loads <- r:
		case <-ctx.Done():
		}
	})
}

// Finish installs a completed TabLoadResult into its target tab.
func (s *Session) Finish(r TabLoadResult) {
	t := s.TabByID(r.TabID)
	if t == nil || r.Gen != t.Gen {
		if r.Page != nil {
			_ = r.Page.Close()
		}
		return
	}
	t.Loading = false
	t.Cancel = nil
	s.dirtyState = true
	if r.Err != nil || r.Page == nil {
		return
	}
	if t.Page != nil && t.Page != r.Page {
		_ = t.Page.Close()
	}
	t.Page, t.Box, t.BoxW, t.Focused = r.Page, r.Box, r.Width, nil
	_, t.DocH = t.Box.Extent()

	entry := Entry{URL: r.Page.URL}
	switch r.Kind {
	case loadNew:
		if t.HPos >= 0 && t.History[t.HPos].URL == entry.URL {
			t.History[t.HPos] = entry
		} else {
			t.History = append(t.History[:t.HPos+1], entry)
			t.HPos++
		}
		t.ScrollY = 0
	case loadHistory:
		idx := tabHistoryIndex(t, t.Pending)
		if idx < 0 {
			idx = t.HPos
		}
		t.HPos = idx
		t.History[idx].URL = entry.URL
		t.ScrollY = t.History[idx].ScrollY
	case loadReload:
		if t.HPos >= 0 && t.HPos < len(t.History) {
			t.History[t.HPos].URL = entry.URL
			t.ScrollY = t.History[t.HPos].ScrollY
		}
	}
	s.clampTabScroll(t)
	if u, err := url.Parse(entry.URL); err == nil && u.Fragment != "" && r.Kind == loadNew {
		s.scrollTabToID(t, u.Fragment)
	}
	s.history.record(s.ctx, entry.URL, t.title())
	if t == s.ActiveTab() {
		s.dirtyFrame = true
	}
	// Honor any window.location navigation triggered during initial script execution.
	s.consumePageEffects(t)
}

func tabHistoryIndex(t *Tab, e Entry) int {
	for _, d := range []int{-1, 1} {
		i := t.HPos + d
		if i >= 0 && i < len(t.History) && t.History[i] == e {
			return i
		}
	}
	return -1
}

// Resize updates the native page viewport size (CSS pixels + Retina scale).
func (s *Session) Resize(cssW, cssH int, scale float64) {
	if scale <= 0 {
		scale = s.scale
	}
	cssW = max(cssW, 100)
	cssH = max(cssH, 100)
	dw := max(int(math.Round(float64(cssW)*scale)), 1)
	dh := max(int(math.Round(float64(cssH)*scale)), 1)
	if cssW == s.cssW && cssH == s.cssH && dw == s.dw && dh == s.dh && scale == s.scale {
		return
	}
	s.cssW, s.cssH, s.dw, s.dh, s.scale = cssW, cssH, dw, dh, scale
	if t := s.ActiveTab(); t != nil {
		s.relayoutTab(t)
	}
	s.dirtyFrame = true
	s.dirtyState = true
}

func (s *Session) relayoutTab(t *Tab) {
	if t == nil || t.Page == nil {
		return
	}
	w := s.layoutW()
	if w != t.BoxW || t.Box == nil {
		t.Box = t.Page.LayoutFocused(w, t.Focused)
		t.BoxW = w
		_, t.DocH = t.Box.Extent()
	}
	s.clampTabScroll(t)
}

func (s *Session) refreshTabLayout(t *Tab) {
	if t == nil || t.Page == nil {
		return
	}
	w := s.layoutW()
	t.Box = t.Page.LayoutFocused(w, t.Focused)
	t.BoxW = w
	_, t.DocH = t.Box.Extent()
	s.clampTabScroll(t)
	s.dirtyFrame = true
	s.dirtyState = true
	s.consumePageEffects(t)
}

// ActivePosted returns the posted-task channel for the active tab's JS runtime
// (delivering async fetch/XHR completions to the owner loop), or nil if none.
func (s *Session) ActivePosted() <-chan func() {
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Runtime == nil {
		return nil
	}
	return t.Page.Runtime.Posted()
}

// NextTickDelay returns how long until the active tab's next JS timer or
// animation frame is due (ok false when idle).
func (s *Session) NextTickDelay() (time.Duration, bool) {
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Runtime == nil {
		return 0, false
	}
	rt := t.Page.Runtime
	delay, ok := rt.NextTimer()
	if rt.WantsFrame() && (!ok || delay > 16*time.Millisecond) {
		delay = 16 * time.Millisecond
		ok = true
	}
	if ok && delay < 4*time.Millisecond {
		delay = 4 * time.Millisecond
	}
	return delay, ok
}

// RunPosted executes one posted JS callback (such as an async fetch/XHR
// completion) on the active tab, drains microtasks, and repaints if needed.
func (s *Session) RunPosted(fn func()) {
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Runtime == nil || fn == nil {
		return
	}
	t.Page.Runtime.RunPosted(fn)
	s.consumePageEffects(t)
}

// TickJS fires due JS timers and animation frames on the active tab and
// repaints if the DOM changed.
func (s *Session) TickJS() {
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Runtime == nil {
		return
	}
	rt := t.Page.Runtime
	rt.Tick(rt.WantsFrame())
	s.consumePageEffects(t)
}

func (s *Session) consumePageEffects(t *Tab) {
	if t == nil || t.Page == nil {
		return
	}
	if t.Page.URLDirty {
		t.Page.URLDirty = false
		if t.HPos >= 0 && t.HPos < len(t.History) {
			t.History[t.HPos].URL = t.Page.URL
		}
		s.dirtyState = true
	}
	if rev, _, _ := t.Page.TelemetrySummary(); rev != t.lastDevToolsRev {
		t.lastDevToolsRev = rev
		s.dirtyState = true
	}
	if t.Page.ConsumeDOMChanged() {
		if t.Page.Doc != nil {
			if titleNode := t.Page.Doc.First("title"); titleNode != nil {
				t.Page.Title = strings.Join(strings.Fields(titleNode.TextContent()), " ")
			}
		}
		t.Box = t.Page.LayoutFocused(float64(s.cssW), t.Focused)
		t.BoxW = float64(s.cssW)
		_, t.DocH = t.Box.Extent()
		s.clampTabScroll(t)
		s.dirtyFrame = true
		s.dirtyState = true
	}
	if t.Page.PendingReload {
		t.Page.PendingReload = false
		s.Reload(t.ID)
		return
	}
	if nav := t.Page.PendingNav; nav != "" {
		t.Page.PendingNav = ""
		if abs, err := t.Page.Resolve(nav); err == nil {
			s.startTab(t, Entry{URL: abs}, loadNew)
		}
	}
}

func (s *Session) maxScroll(t *Tab) float64 {
	if t == nil {
		return 0
	}
	return math.Max(0, t.DocH-s.layoutH())
}

func (s *Session) clampTabScroll(t *Tab) {
	if t == nil {
		return
	}
	y := math.Round(math.Min(math.Max(0, t.ScrollY), s.maxScroll(t)))
	if y != t.ScrollY {
		t.ScrollY = y
		if t == s.ActiveTab() {
			s.dirtyFrame = true
			s.dirtyState = true
		}
	}
}

func (s *Session) scrollTabToID(t *Tab, id string) bool {
	if t == nil || t.Box == nil {
		return false
	}
	if bx := t.Box.ByID(id); bx != nil {
		t.ScrollY = bx.Y
		s.clampTabScroll(t)
		return true
	}
	return false
}

// Scroll scrolls the active tab vertically by dy viewport CSS pixels (positive = down).
func (s *Session) Scroll(dy float64) {
	t := s.ActiveTab()
	if t == nil {
		return
	}
	prev := t.ScrollY
	t.ScrollY = math.Round(math.Min(math.Max(0, t.ScrollY+dy/s.effectiveZoom()), s.maxScroll(t)))
	if t.ScrollY != prev {
		s.dirtyFrame = true
		s.dirtyState = true
	}
}

// Hover hit-tests CSS coordinates (x, y) in the active tab viewport and updates
// HoverURL and Cursor ("pointer" over links/buttons, "text" over inputs).
func (s *Session) Hover(cssX, cssY float64) (linkURL, cursor string) {
	t := s.ActiveTab()
	cursor = "default"
	if t != nil && t.Box != nil && t.Page != nil {
		z := s.effectiveZoom()
		n := t.Box.HitTest(cssX/z, cssY/z+t.ScrollY)
		if a := closestLink(n); a != nil {
			if u, err := t.Page.Resolve(a.Get("href")); err == nil {
				linkURL = u
				cursor = "pointer"
			}
		} else if el := closestInteractive(t.Page.Doc, n); el != nil {
			switch el.Tag {
			case "button":
				cursor = "pointer"
			case "input", "textarea":
				if strings.EqualFold(el.Get("type"), "checkbox") || strings.EqualFold(el.Get("type"), "radio") || strings.EqualFold(el.Get("type"), "submit") {
					cursor = "pointer"
				} else {
					cursor = "text"
				}
			}
		}
	}
	if linkURL != s.hoverURL || cursor != s.cursor {
		s.hoverURL = linkURL
		s.cursor = cursor
		s.dirtyState = true
	}
	return linkURL, cursor
}

func closestInteractive(doc, n *dom.Node) *dom.Node {
	for cur := n; cur != nil; cur = cur.Parent {
		if cur.Type == dom.TypeElement {
			switch cur.Tag {
			case "button", "input", "textarea", "select":
				return cur
			case "label":
				if forID := strings.TrimSpace(cur.Get("for")); forID != "" && doc != nil {
					if target := doc.ByID(forID); target != nil {
						return target
					}
				}
				var nested *dom.Node
				cur.Walk(func(ch *dom.Node) {
					if nested != nil || ch.Type != dom.TypeElement {
						return
					}
					if ch.Tag == "textarea" || ch.Tag == "select" || (ch.Tag == "input" && !strings.EqualFold(ch.Get("type"), "hidden")) {
						nested = ch
					}
				})
				if nested != nil {
					return nested
				}
			}
		}
	}
	return nil
}

func closestForm(n *dom.Node) *dom.Node {
	for ; n != nil; n = n.Parent {
		if n.Type == dom.TypeElement && n.Tag == "form" {
			return n
		}
	}
	return nil
}

func (s *Session) setFocus(t *Tab, next *dom.Node) {
	if t == nil || t.Focused == next {
		return
	}
	prev := t.Focused
	t.Focused = next
	if t.Page != nil && t.Page.Runtime != nil && t.Page.JSDOM != nil {
		if prev != nil {
			pid := t.Page.JSDOM.ID(prev)
			_ = t.Page.Eval(fmt.Sprintf(`(function(){ const el = __wrap(%d); if (el && typeof el.blur === "function") el.blur(); })();`, pid), "blur")
		}
		if next != nil {
			fid := t.Page.JSDOM.ID(next)
			_ = t.Page.Eval(fmt.Sprintf(`(function(){ const el = __wrap(%d); if (el && typeof el.focus === "function") el.focus(); })();`, fid), "focus")
		}
	}
	s.refreshTabLayout(t)
}

func focusableInputs(doc *dom.Node) []*dom.Node {
	var out []*dom.Node
	if doc == nil {
		return nil
	}
	doc.Walk(func(n *dom.Node) {
		if n.Type != dom.TypeElement {
			return
		}
		if n.HasAttr("hidden") || n.HasAttr("disabled") {
			return
		}
		if n.Tag == "textarea" {
			out = append(out, n)
			return
		}
		if n.Tag == "input" {
			if !strings.EqualFold(n.Get("type"), "hidden") {
				out = append(out, n)
			}
		}
	})
	return out
}

// Click handles a mouse click at CSS viewport coordinates (cssX, cssY).
// button 1 = primary, button 2 = middle (opens links in new background tab).
// openInNewTab (e.g. Cmd+Click on macOS) opens links in a new tab.
func (s *Session) Click(cssX, cssY float64, button int, openInNewTab bool) {
	t := s.ActiveTab()
	if t == nil || t.Box == nil || t.Page == nil {
		return
	}
	z := s.effectiveZoom()
	cssX /= z
	cssY /= z
	n := t.Box.HitTest(cssX, cssY+t.ScrollY)
	if n == nil {
		s.setFocus(t, nil)
		return
	}
	inter := closestInteractive(t.Page.Doc, n)
	if inter != nil && (inter.Tag == "input" || inter.Tag == "textarea") {
		s.setFocus(t, inter)
		// Toggle checkbox checked state on click.
		if inter.Tag == "input" && strings.EqualFold(inter.Get("type"), "checkbox") {
			if inter.HasAttr("checked") {
				inter.RemoveAttr("checked")
			} else {
				inter.SetAttr("checked", "")
			}
			if t.Page.Runtime != nil && t.Page.JSDOM != nil {
				cid := t.Page.JSDOM.ID(inter)
				_ = t.Page.Eval(fmt.Sprintf(`(function(){ const el = __wrap(%d); if (el) { el.checked = %v; el.dispatchEvent(new Event("input", { bubbles: true })); el.dispatchEvent(new Event("change", { bubbles: true })); } })();`, cid, inter.HasAttr("checked")), "checkbox")
			}
			s.refreshTabLayout(t)
		}
	} else {
		s.setFocus(t, nil)
	}
	// Dispatch click JS event if the page has a live JS runtime.
	clickPrevented := false
	if t.Page.Runtime != nil && t.Page.JSDOM != nil {
		el := n
		if el.Type != dom.TypeElement {
			el = el.Parent
		}
		if el != nil && el.Type == dom.TypeElement {
			id := t.Page.JSDOM.ID(el)
			_ = t.Page.Eval(fmt.Sprintf(`(function(){
				const el = __wrap(%d);
				globalThis.__lastClickDefaultPrevented = false;
				if (!el) return;
				const opts = { bubbles: true, cancelable: true, composed: true, clientX: %g, clientY: %g, button: 0, buttons: 1 };
				el.dispatchEvent(new PointerEvent("pointerdown", opts));
				el.dispatchEvent(new MouseEvent("mousedown", opts));
				el.dispatchEvent(new PointerEvent("pointerup", Object.assign({}, opts, { buttons: 0 })));
				el.dispatchEvent(new MouseEvent("mouseup", Object.assign({}, opts, { buttons: 0 })));
				const cev = new MouseEvent("click", Object.assign({}, opts, { buttons: 0, detail: 1 }));
				el.dispatchEvent(cev);
				globalThis.__lastClickDefaultPrevented = !!cev.defaultPrevented;
			})();`, id, cssX, cssY), "click")
			if v, err := t.Page.Runtime.VM().Eval(`Boolean(globalThis.__lastClickDefaultPrevented)`, 0); err == nil {
				if p, ok := v.(bool); ok && p {
					clickPrevented = true
				}
			}
			s.refreshTabLayout(t)
		}
	}

	// Clicking a submit button (<button>, <button type="submit">, <input type="submit">)
	// inside a <form> dispatches submit and submits the form with the button's name=value.
	if !clickPrevented && inter != nil && isSubmitControl(inter) {
		if form := closestForm(inter); form != nil {
			shouldSubmit := true
			if t.Page.Runtime != nil && t.Page.JSDOM != nil {
				fid := t.Page.JSDOM.ID(form)
				_ = t.Page.Eval(fmt.Sprintf(`(function(){
					const f = __wrap(%d);
					globalThis.__lastSubmitDefaultPrevented = false;
					if (!f) return;
					const ev = new Event("submit", { bubbles: true, cancelable: true });
					f.dispatchEvent(ev);
					globalThis.__lastSubmitDefaultPrevented = !!ev.defaultPrevented;
				})();`, fid), "submit")
				if v, err := t.Page.Runtime.VM().Eval(`Boolean(globalThis.__lastSubmitDefaultPrevented)`, 0); err == nil {
					if p, ok := v.(bool); ok && p {
						shouldSubmit = false
					}
				}
				s.refreshTabLayout(t)
			}
			if shouldSubmit {
				s.submitNativeForm(t, form, inter)
				return
			}
		}
	}

	if a := closestLink(n); a != nil {
		href := strings.TrimSpace(a.Get("href"))
		if href == "" || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			return
		}
		if strings.HasPrefix(strings.ToLower(href), "chromiumgo://") {
			if button == 2 || openInNewTab {
				s.NewTab(href, !openInNewTab || button != 2)
			} else {
				s.NavigateTab(t.ID, href)
			}
			return
		}
		abs, err := t.Page.Resolve(href)
		if err != nil {
			return
		}
		if a.HasAttr("download") {
			s.DownloadURL(abs, strings.TrimSpace(a.Get("download")))
			return
		}
		if button == 2 || openInNewTab {
			s.NewTab(abs, button != 2)
			return
		}
		// Same-document fragment scroll.
		cur, err1 := url.Parse(t.url())
		next, err2 := url.Parse(abs)
		if err1 == nil && err2 == nil && next.Fragment != "" {
			c, nx := *cur, *next
			c.Fragment, nx.Fragment = "", ""
			if c == nx {
				s.saveTabScroll(t)
				t.History = append(t.History[:t.HPos+1], Entry{URL: abs})
				t.HPos++
				if !s.scrollTabToID(t, next.Fragment) {
					t.ScrollY = 0
				}
				s.dirtyFrame = true
				s.dirtyState = true
				return
			}
		}
		s.startTab(t, Entry{URL: abs}, loadNew)
	}
}

func isSubmitControl(n *dom.Node) bool {
	if n == nil || n.Type != dom.TypeElement || n.HasAttr("disabled") {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(n.Get("type")))
	switch n.Tag {
	case "button":
		return t == "" || t == "submit"
	case "input":
		return t == "submit" || t == "image"
	}
	return false
}

func defaultSubmitControl(form *dom.Node) *dom.Node {
	if form == nil {
		return nil
	}
	var found *dom.Node
	form.Walk(func(n *dom.Node) {
		if found == nil && isSubmitControl(n) {
			found = n
		}
	})
	return found
}

// Paste inserts clipboard text into the active tab's focused input/textarea
// and dispatches a JS input event.
func (s *Session) Paste(text string) {
	t := s.ActiveTab()
	if t == nil || t.Focused == nil || t.Page == nil || text == "" {
		return
	}
	if t.Focused.Tag == "input" {
		// Strip newlines for single-line inputs.
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r", ""), "\n", "")
	}
	if text == "" {
		return
	}
	cur := t.Focused.Get("value") + text
	t.Focused.SetAttr("value", cur)
	if t.Page.Runtime != nil && t.Page.JSDOM != nil {
		id := t.Page.JSDOM.ID(t.Focused)
		_ = t.Page.Eval(fmt.Sprintf(`(function(){ const el = __wrap(%d); if (el) { el.value = %q; el.dispatchEvent(new Event("input", { bubbles: true })); } })();`, id, cur), "paste")
	}
	s.refreshTabLayout(t)
}

func (s *Session) submitNativeForm(t *Tab, form, submitter *dom.Node) {
	if t == nil || t.Page == nil || form == nil {
		return
	}
	curURL := t.url()
	action := strings.TrimSpace(form.Get("action"))
	if action == "" {
		action = curURL
	}
	targetURL, err := t.Page.Resolve(action)
	if err != nil {
		return
	}
	vals := url.Values{}
	form.Walk(func(n *dom.Node) {
		if n.Type != dom.TypeElement || n.HasAttr("disabled") {
			return
		}
		if n.Tag == "select" {
			name := n.Get("name")
			if name == "" {
				return
			}
			var selVal string
			var hasFirst bool
			n.Walk(func(opt *dom.Node) {
				if opt.Type != dom.TypeElement || opt.Tag != "option" {
					return
				}
				v := opt.Get("value")
				if !opt.HasAttr("value") {
					v = strings.TrimSpace(opt.TextContent())
				}
				if !hasFirst {
					selVal = v
					hasFirst = true
				}
				if opt.HasAttr("selected") {
					selVal = v
				}
			})
			if hasFirst {
				vals.Add(name, selVal)
			}
			return
		}
		if n.Tag != "input" && n.Tag != "textarea" {
			return
		}
		name := n.Get("name")
		if name == "" {
			return
		}
		inType := strings.ToLower(strings.TrimSpace(n.Get("type")))
		if inType == "submit" || inType == "button" || inType == "reset" || inType == "image" {
			return
		}
		if inType == "checkbox" || inType == "radio" {
			checked := n.HasAttr("checked")
			if t.Page != nil && t.Page.Runtime != nil && t.Page.JSDOM != nil {
				if v, err := t.Page.Runtime.Call("__controlChecked", t.Page.JSDOM.ID(n)); err == nil {
					if b, ok := v.(bool); ok {
						checked = b
					}
				}
			}
			if !checked {
				return
			}
		}
		val := n.Get("value")
		if t.Page != nil && t.Page.Runtime != nil && t.Page.JSDOM != nil {
			if v, err := t.Page.Runtime.Call("__controlValue", t.Page.JSDOM.ID(n)); err == nil {
				if s, ok := v.(string); ok {
					val = s
				}
			}
		}
		vals.Add(name, val)
		if s.store != nil && val != "" && len(val) <= 256 &&
			inType != "password" && inType != "hidden" && inType != "checkbox" && inType != "radio" {
			lname := strings.ToLower(name)
			if !strings.Contains(lname, "pass") && !strings.Contains(lname, "token") && !strings.Contains(lname, "csrf") && !strings.Contains(lname, "secret") {
				_ = s.store.UpsertAutofill(s.ctx, store.AutofillEntry{Name: name, Value: val, Count: 1})
			}
		}
	})
	if submitter != nil && !submitter.HasAttr("disabled") {
		if sname := submitter.Get("name"); sname != "" {
			vals.Add(sname, submitter.Get("value"))
		}
	}
	if strings.EqualFold(strings.TrimSpace(form.Get("method")), "post") {
		// Perform POST navigation via Fetcher.Do in background and install resulting page.
		s.stopTab(t)
		t.Gen++
		gen := t.Gen
		ctx, cancel := context.WithCancel(s.ctx)
		t.Cancel = cancel
		t.Loading = true
		t.Pending, t.PendKnd = Entry{URL: targetURL}, loadNew
		s.dirtyState = true
		width, height := float64(s.cssW), float64(s.cssH)
		f, st := s.fetcher, s.store
		body := []byte(vals.Encode())
		s.Go(func() {
			r := TabLoadResult{TabID: t.ID, Gen: gen, Kind: loadNew, Request: targetURL, Width: width}
			hdr := make(map[string][]string)
			hdr["Content-Type"] = []string{"application/x-www-form-urlencoded"}
			if curURL != "" {
				hdr["Referer"] = []string{curURL}
				if cu, err := url.Parse(curURL); err == nil && cu.Scheme != "" && cu.Host != "" {
					hdr["Origin"] = []string{cu.Scheme + "://" + cu.Host}
				}
			}
			res, err := f.Do(ctx, fetch.Request{Method: "POST", URL: targetURL, Header: hdr, Body: body})
			if err != nil && (res == nil || len(res.Body) == 0) {
				r.Err = err
			} else {
				finalURL := targetURL
				if res.URL != "" {
					finalURL = res.URL
				}
				r.Page, r.Err = content.LoadHTMLWithOptions(ctx, finalURL, string(res.Body), content.Options{
					ViewportWidth:  width,
					ViewportHeight: height,
					Fetcher:        f,
					Store:          st,
					WallClock:      true,
				})
			}
			if r.Err == nil && r.Page != nil {
				r.Box = r.Page.Layout(width)
			}
			select {
			case s.loads <- r:
			case <-ctx.Done():
			}
		})
		return
	}
	u, err := url.Parse(targetURL)
	if err != nil {
		return
	}
	u.RawQuery = vals.Encode()
	s.startTab(t, Entry{URL: u.String()}, loadNew)
}

func deleteLastWord(s string) string {
	rs := []rune(s)
	i := len(rs)
	for i > 0 && (rs[i-1] == ' ' || rs[i-1] == '\t') {
		i--
	}
	for i > 0 && rs[i-1] != ' ' && rs[i-1] != '\t' && rs[i-1] != '/' && rs[i-1] != '.' && rs[i-1] != '-' {
		i--
	}
	return string(rs[:i])
}

// KeyPress handles focused form input typing, Tab focus cycling, and navigation shortcuts.
func (s *Session) KeyPress(k Key) {
	t := s.ActiveTab()
	if t != nil && t.Page != nil && k.Name == "Tab" && !k.Ctrl && !k.Alt && !k.Meta {
		inputs := focusableInputs(t.Page.Doc)
		if len(inputs) > 0 {
			idx := -1
			for i, el := range inputs {
				if el == t.Focused {
					idx = i
					break
				}
			}
			if k.Shift {
				if idx <= 0 {
					idx = len(inputs) - 1
				} else {
					idx--
				}
			} else {
				idx = (idx + 1) % len(inputs)
			}
			s.setFocus(t, inputs[idx])
			return
		}
	}
	if t != nil && t.Focused != nil && t.Page != nil {
		if k.Name == "Escape" && !k.Ctrl && !k.Alt && !k.Meta {
			s.setFocus(t, nil)
			return
		}
		if k.Name == "Enter" && !k.Ctrl && !k.Alt && !k.Meta {
			form := closestForm(t.Focused)
			shouldSubmit := form != nil
			if t.Page.Runtime != nil && t.Page.JSDOM != nil {
				id := t.Page.JSDOM.ID(t.Focused)
				_ = t.Page.Eval(fmt.Sprintf(`(function(){
					const el = __wrap(%d);
					if (!el) return;
					const ko = { key: "Enter", code: "Enter", keyCode: 13, which: 13, bubbles: true, cancelable: true, composed: true };
					el.dispatchEvent(new KeyboardEvent("keydown", ko));
					el.dispatchEvent(new KeyboardEvent("keypress", ko));
					el.dispatchEvent(new Event("change", { bubbles: true }));
					let p = el.parentNode;
					globalThis.__lastSubmitDefaultPrevented = false;
					while (p) {
						if (p.tagName === "FORM") {
							const ev = new Event("submit", { bubbles: true, cancelable: true });
							p.dispatchEvent(ev);
							globalThis.__lastSubmitDefaultPrevented = !!ev.defaultPrevented;
							break;
						}
						p = p.parentNode;
					}
					el.dispatchEvent(new KeyboardEvent("keyup", ko));
				})();`, id), "enter")
				if v, err := t.Page.Runtime.VM().Eval(`Boolean(globalThis.__lastSubmitDefaultPrevented)`, 0); err == nil {
					if prevented, ok := v.(bool); ok && prevented {
						shouldSubmit = false
					}
				}
				s.refreshTabLayout(t)
			}
			if shouldSubmit && form != nil && (strings.TrimSpace(form.Get("action")) != "" || strings.EqualFold(strings.TrimSpace(form.Get("method")), "post")) {
				s.submitNativeForm(t, form, defaultSubmitControl(form))
			}
			return
		}
		cur := t.Focused.Get("value")
		changed := false
		keyName := k.Name
		switch {
		case (k.Name == "Backspace" && k.Meta) || (k.Ctrl && !k.Meta && (k.Rune == 'u' || k.Rune == 'U')):
			if len(cur) > 0 {
				cur = ""
				keyName = "Backspace"
				changed = true
			}
		case (k.Name == "Backspace" && k.Alt) || (k.Ctrl && !k.Meta && (k.Rune == 'w' || k.Rune == 'W')):
			if len(cur) > 0 {
				next := deleteLastWord(cur)
				if next != cur {
					cur = next
					keyName = "Backspace"
					changed = true
				}
			}
		case k.Name == "Backspace" && !k.Ctrl && !k.Alt && !k.Meta:
			if len(cur) > 0 {
				rs := []rune(cur)
				cur = string(rs[:len(rs)-1])
				changed = true
			}
		case k.Rune >= 32 && !k.Ctrl && !k.Alt && !k.Meta:
			cur += string(k.Rune)
			keyName = string(k.Rune)
			changed = true
		}
		if changed {
			t.Focused.SetAttr("value", cur)
			if t.Page.Runtime != nil && t.Page.JSDOM != nil {
				id := t.Page.JSDOM.ID(t.Focused)
				_ = t.Page.Eval(fmt.Sprintf(`(function(){
					const el = __wrap(%d);
					if (!el) return;
					el.dispatchEvent(new KeyboardEvent("keydown", { key: %q, bubbles: true, cancelable: true }));
					el.value = %q;
					el.dispatchEvent(new Event("input", { bubbles: true }));
					el.dispatchEvent(new KeyboardEvent("keyup", { key: %q, bubbles: true }));
				})();`, id, keyName, cur, keyName), "input")
			}
			s.refreshTabLayout(t)
			return
		}
		// While focused in a text input, do not trigger single-key or Cmd+Arrow navigation.
		if !k.Ctrl && !k.Meta && !k.Alt {
			return
		}
		if k.Meta && (k.Name == "Left" || k.Name == "Right" || k.Name == "Up" || k.Name == "Down") {
			return
		}
	}

	mod := k.Ctrl || k.Meta
	page := float64(s.cssH) - lineStep
	switch {
	case mod && k.Shift && (k.Rune == 't' || k.Rune == 'T'):
		s.ReopenClosedTab()
	case mod && !k.Shift && (k.Rune == 't' || k.Rune == 'T'):
		s.NewTab(URLNewTab, true)
	case mod && (k.Rune == 'w' || k.Rune == 'W'):
		if t != nil {
			s.CloseTab(t.ID)
		}
	case (mod && (k.Rune == 'r' || k.Rune == 'R')) || k.Name == "F5":
		if t != nil {
			s.Reload(t.ID)
		}
	case mod && (k.Rune == '=' || k.Rune == '+'):
		s.ZoomIn()
	case mod && k.Rune == '-':
		s.ZoomOut()
	case mod && k.Rune == '0':
		s.ZoomReset()
	case (k.Meta && !k.Alt && k.Name == "Left") || (k.Alt && !k.Meta && k.Name == "Left"):
		if t != nil {
			s.Back(t.ID)
		}
	case (k.Meta && !k.Alt && k.Name == "Right") || (k.Alt && !k.Meta && k.Name == "Right"):
		if t != nil {
			s.Forward(t.ID)
		}
	case k.Name == "Escape" || (k.Meta && k.Rune == '.'):
		if t != nil {
			s.Stop(t.ID)
		}
	case (k.Meta && k.Name == "Up") || k.Name == "Home":
		if t != nil {
			t.ScrollY = 0
			s.dirtyFrame = true
			s.dirtyState = true
		}
	case (k.Meta && k.Name == "Down") || k.Name == "End":
		if t != nil {
			t.ScrollY = s.maxScroll(t)
			s.dirtyFrame = true
			s.dirtyState = true
		}
	case (k.Alt && k.Name == "Down") || k.Name == "PageDown" || (k.Rune == ' ' && !k.Shift && !mod && !k.Alt):
		s.Scroll(page)
	case (k.Alt && k.Name == "Up") || k.Name == "PageUp" || (k.Rune == ' ' && k.Shift && !mod && !k.Alt):
		s.Scroll(-page)
	case k.Name == "Down":
		s.Scroll(lineStep)
	case k.Name == "Up":
		s.Scroll(-lineStep)
	}
}

// Suggest returns live Omnibox autocomplete suggestions combining:
//  1. Direct URL or search action for the typed input
//  2. Open tab switches ("tab")
//  3. Matching visited history ("history")
//  4. Built-in pages & quick launch sites ("builtin")
func (s *Session) Suggest(query string) []OmniboxSuggestion {
	q := strings.TrimSpace(query)
	low := strings.ToLower(q)
	var out []OmniboxSuggestion
	seen := map[string]bool{}

	if q != "" {
		resolved, isSearch := ResolveOmnibox(q, s.searchTemplate)
		if isSearch {
			out = append(out, OmniboxSuggestion{
				Kind:  "search",
				Title: fmt.Sprintf("Search DuckDuckGo for %q", q),
				URL:   resolved,
				Input: q,
			})
		} else {
			out = append(out, OmniboxSuggestion{
				Kind:  "url",
				Title: resolved,
				URL:   resolved,
				Input: resolved,
			})
		}
		seen[resolved] = true
	}

	// Open tabs matching query.
	for _, t := range s.tabs {
		u := t.url()
		title := t.title()
		if q != "" && !strings.Contains(strings.ToLower(u), low) && !strings.Contains(strings.ToLower(title), low) {
			continue
		}
		if q == "" {
			continue // don't clutter empty query with current tabs
		}
		out = append(out, OmniboxSuggestion{
			Kind:  "tab",
			Title: "Switch to tab: " + title,
			URL:   u,
			Input: u,
			TabID: t.ID,
		})
	}

	// Browsing history matches.
	for _, h := range s.history.list() {
		if seen[h.URL] {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(h.URL), low) && !strings.Contains(strings.ToLower(h.Title), low) {
			continue
		}
		title := h.Title
		if title == "" {
			title = h.URL
		}
		out = append(out, OmniboxSuggestion{
			Kind:  "history",
			Title: title,
			URL:   h.URL,
			Input: h.URL,
		})
		seen[h.URL] = true
		if len(out) >= 8 {
			break
		}
	}

	// Quick sites / built-in pages.
	for _, bq := range builtinQuickSites {
		if len(out) >= 10 {
			break
		}
		if seen[bq.URL] {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(bq.URL), low) && !strings.Contains(strings.ToLower(bq.Title), low) {
			continue
		}
		out = append(out, OmniboxSuggestion{
			Kind:  "builtin",
			Title: bq.Title,
			URL:   bq.URL,
			Input: bq.URL,
		})
		seen[bq.URL] = true
	}
	return out
}

// Scale returns the current HiDPI device pixel scale factor.
func (s *Session) Scale() float64 { return s.scale }

// Snapshot returns the current StateSnapshot and clears DirtyState.
func (s *Session) Snapshot() StateSnapshot {
	s.dirtyState = false
	infos := make([]TabInfo, len(s.tabs))
	activeID := 0
	for i, t := range s.tabs {
		infos[i] = t.info()
		if i == s.active {
			activeID = t.ID
		}
	}
	var isBookmarked, readerMode, adBlock bool
	var blockedCount int64
	if t := s.ActiveTab(); t != nil {
		readerMode = t.readerActive
		if s.store != nil {
			isBookmarked = s.store.IsBookmarked(s.ctx, t.url())
		}
	}
	if s.fetcher != nil {
		adBlock = s.fetcher.BlockTrackers
		blockedCount = s.fetcher.BlockedCount.Load()
	}
	return StateSnapshot{
		Tabs:         infos,
		ActiveTabID:  activeID,
		HoverURL:     s.hoverURL,
		Cursor:       s.cursor,
		ViewportW:    s.cssW,
		ViewportH:    s.cssH,
		Scale:        s.scale,
		Zoom:         s.effectiveZoom(),
		BuildCommit:  currentBuildCommit(),
		IsBookmarked: isBookmarked,
		DarkMode:     css.DarkMode(),
		ReaderMode:   readerMode,
		AdBlock:      adBlock,
		BlockedCount: blockedCount,
		UserAgent:    s.UserAgent(),
		Bookmarks:    s.ListBookmarks(),
	}
}

// PageFrame renders ONLY the active tab's visible web page viewport (dw×dh
// device pixels, NRGBA) with no baked-in toolbar, for native UI compositing.
func (s *Session) PageFrame() *image.NRGBA {
	s.dirtyFrame = false
	t := s.ActiveTab()
	paintScale := s.scale * s.effectiveZoom()
	sy := 0
	if t != nil {
		sy = int(math.Round(t.ScrollY * paintScale))
	}
	if s.frameBuf == nil || s.frameBuf.Rect.Dx() != s.dw || s.frameBuf.Rect.Dy() != s.dh {
		s.frameBuf = image.NewNRGBA(image.Rect(0, 0, s.dw, s.dh))
	}
	view := &image.NRGBA{
		Pix:    s.frameBuf.Pix,
		Stride: s.frameBuf.Stride,
		Rect:   image.Rect(0, sy, s.dw, sy+s.dh),
	}
	if t != nil && t.Box != nil {
		paint.PaintScaled(view, t.Box, paintScale)
		s.paintFindHighlights(view, t, paintScale)
	} else {
		skia.Fill(view, view.Bounds(), white)
	}
	// Normalize Rect.Min to (0,0) so callers can read Pix directly as row-major RGBA.
	view.Rect = image.Rect(0, 0, s.dw, s.dh)
	return view
}

// Close releases all open tab runtimes cleanly and persists open tab URLs for session restore.
func (s *Session) Close() {
	if s.store != nil {
		var urls []string
		for _, t := range s.tabs {
			if u := t.url(); u != "" && !strings.HasPrefix(u, "about:") {
				urls = append(urls, u)
			}
		}
		if len(urls) > 0 {
			_ = s.store.SaveSessionTabs(s.ctx, urls, s.active)
		}
	}
	for _, t := range s.tabs {
		s.stopTab(t)
		if t.Page != nil {
			_ = t.Page.Close()
			t.Page = nil
		}
	}
}
