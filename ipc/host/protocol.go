// Package host wires ChromiumGo's multi-tab browser.Session to a native UI
// process (macOS Darwin SwiftUI/AppKit) over GoDeep-style AF_UNIX uilink IPC.
//
// Following godeep/docs/os/UILink.md Rule 6 ("frames are for control, not bulk"),
// rendered RGBA viewports are written to a double-buffered file pair in a private
// per-process temp directory and announced to the native UI via lightweight
// JSON "frame" notices carrying the path, dimensions, stride, and sequence id.
package host

import "github.com/darianmavgo/chromiumgo/browser"

// EngineVersion identifies this browser engine build in the UILink handshake.
const EngineVersion = "0.2.0"

// Method names spoken between the native macOS UI and the Go engine process.
const (
	MethodPing           = "ping"
	MethodStateGet       = "state.get"
	MethodTabNew         = "tab.new"
	MethodTabClose       = "tab.close"
	MethodTabReopen      = "tab.reopen"
	MethodTabDuplicate   = "tab.duplicate"
	MethodTabSelect      = "tab.select"
	MethodTabSelectIndex = "tab.select_index"
	MethodTabNext        = "tab.next"
	MethodTabPrev        = "tab.prev"
	MethodZoomIn         = "zoom.in"
	MethodZoomOut        = "zoom.out"
	MethodZoomReset      = "zoom.reset"
	MethodNavGo          = "nav.go"
	MethodNavBack        = "nav.back"
	MethodNavForward     = "nav.forward"
	MethodNavReload      = "nav.reload"
	MethodNavStop        = "nav.stop"
	MethodOmniboxSuggest = "omnibox.suggest"
	MethodViewportResize = "viewport.resize"
	MethodInputClick     = "input.click"
	MethodInputHover     = "input.hover"
	MethodInputScroll    = "input.scroll"
	MethodInputKey       = "input.key"
	MethodInputPaste     = "input.paste"
	MethodFrameSnapshot  = "frame.snapshot"
	MethodDevToolsGet    = "devtools.get"
	MethodDevToolsEval   = "devtools.eval"
	MethodDevToolsDOM    = "devtools.dom"
	MethodDevToolsClear  = "devtools.clear"
	MethodDevToolsReport  = "devtools.report"
	MethodFindQuery       = "find.query"
	MethodBookmarkToggle  = "bookmark.toggle"
	MethodAutofillSuggest = "autofill.suggest"
	MethodAutofillApply   = "autofill.apply"
	MethodSecretsFill     = "secrets.fill"
	MethodPageCopyText    = "page.copy_text"
	MethodToggleDark      = "prefs.toggle_dark"
	MethodToggleReader    = "prefs.toggle_reader"
	MethodToggleAdBlock   = "prefs.toggle_adblock"
	MethodSetUserAgent    = "prefs.set_user_agent"
	MethodUIView          = "ui.view"
	MethodUIInput         = "ui.input"
	MethodEngineShutdown  = "engine.shutdown"
)

// Unsolicited notice names (id == 0) pushed from the Go engine to the UI.
const (
	NoticeState = "state"
	NoticeFrame = "frame"
)

type OKResult struct {
	OK bool `json:"ok"`
}

// UIViewParams requests server-rendered native UI markup ("xaml" or "swiftui").
type UIViewParams struct {
	Format string `json:"format,omitempty"` // "xaml" (default) or "swiftui"
}

// UIViewResult carries the Go-emitted declarative UI markup and current state.
type UIViewResult struct {
	Format string                `json:"format"`
	Markup string                `json:"markup"`
	State  browser.StateSnapshot `json:"state"`
}

// UIInputParams routes an interactive event from a Go-emitted native element
// (by x:Name / action ID) back to the browser session.
type UIInputParams struct {
	Target string `json:"target"`
	Event  string `json:"event,omitempty"` // "click", "submit", etc.
	Value  string `json:"value,omitempty"`
}

type PingResult struct {
	OK      bool   `json:"ok"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
}

type TabNewParams struct {
	URL      string `json:"url,omitempty"`
	Activate *bool  `json:"activate,omitempty"`
}

type TabResult struct {
	TabID int `json:"tab_id"`
}

type ZoomResult struct {
	Zoom float64 `json:"zoom"`
}

type TabIDParams struct {
	TabID int `json:"tab_id,omitempty"`
}

type TabIndexParams struct {
	Index int `json:"index"`
}

type NavParams struct {
	TabID int    `json:"tab_id,omitempty"`
	Input string `json:"input"`
}

type SuggestParams struct {
	Query string `json:"query"`
}

type SuggestResult struct {
	Suggestions []browser.OmniboxSuggestion `json:"suggestions"`
}

type ResizeParams struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Scale  float64 `json:"scale"`
}

type ClickParams struct {
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	Button       int     `json:"button,omitempty"`
	OpenInNewTab bool    `json:"open_in_new_tab,omitempty"`
}

type HoverParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type HoverResult struct {
	LinkURL string `json:"link_url,omitempty"`
	Cursor  string `json:"cursor"`
}

type ScrollParams struct {
	DX float64 `json:"dx,omitempty"`
	DY float64 `json:"dy"`
}

type KeyParams struct {
	Rune  string `json:"rune,omitempty"`
	Name  string `json:"name,omitempty"`
	Ctrl  bool   `json:"ctrl,omitempty"`
	Alt   bool   `json:"alt,omitempty"`
	Shift bool   `json:"shift,omitempty"`
	Meta  bool   `json:"meta,omitempty"`
}

type PasteParams struct {
	Text string `json:"text"`
}

type SnapshotParams struct {
	Path string `json:"path"`
}

type SnapshotResult struct {
	Path   string `json:"path"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// FrameNotice tells the native macOS UI that a new RGBA viewport frame has
// been written to Path (one of two alternating slots in a double-buffered pair).
type FrameNotice struct {
	Seq    uint64  `json:"seq"`
	TabID  int     `json:"tab_id"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Stride int     `json:"stride"`
	Scale  float64 `json:"scale"`
	Format string  `json:"format"` // "rgba8"
	Path   string  `json:"path"`
}

type DevToolsEvalParams struct {
	TabID int    `json:"tab_id,omitempty"`
	Expr  string `json:"expr"`
}

type DevToolsDOMParams struct {
	TabID    int    `json:"tab_id,omitempty"`
	Selector string `json:"selector,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

type DevToolsClearParams struct {
	TabID  int    `json:"tab_id,omitempty"`
	Target string `json:"target,omitempty"` // "console", "network", "all"
}

type DevToolsReportResult struct {
	TabID    int    `json:"tab_id"`
	Markdown string `json:"markdown"`
}

type FindQueryParams struct {
	Query string `json:"query"`
	Step  int    `json:"step,omitempty"`
}

type ToggleResult struct {
	Enabled bool `json:"enabled"`
}

type CopyTextResult struct {
	Text string `json:"text"`
}

type AutofillApplyParams struct {
	Value string `json:"value"`
}

type SecretsFillParams struct {
	Username string `json:"username,omitempty"`
	Submit   bool   `json:"submit,omitempty"`
}

type SecretsFillResult struct {
	OK       bool   `json:"ok"`
	Username string `json:"username,omitempty"`
	Error    string `json:"error,omitempty"`
}

type SetUserAgentParams struct {
	UserAgent string `json:"user_agent"`
}

type UserAgentResult struct {
	UserAgent string `json:"user_agent"`
}
