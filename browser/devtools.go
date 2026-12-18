package browser

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/content"
)

// DevToolsState is a live inspection snapshot for one browser tab: JS console
// logs, network requests, storage, cookies, and document/layout diagnostics.
type DevToolsState struct {
	TabID         int                    `json:"tab_id"`
	URL           string                 `json:"url"`
	Title         string                 `json:"title"`
	Origin        string                 `json:"origin,omitempty"`
	BuildCommit   string                 `json:"build_commit,omitempty"`
	Rev           uint64                 `json:"rev"`
	Console       []content.ConsoleEntry `json:"console"`
	Network       []content.NetworkEntry `json:"network"`
	Warnings      []string               `json:"warnings,omitempty"`
	Cookies       map[string]string      `json:"cookies"`
	LocalStorage  map[string]string      `json:"local_storage"`
	DOMNodes      int                    `json:"dom_nodes"`
	LayoutBoxes   int                    `json:"layout_boxes"`
	ScriptsRun    int                    `json:"scripts_run"`
	JSErrorCount  int                    `json:"js_error_count"`
	ViewportW     int                    `json:"viewport_w"`
	ViewportH     int                    `json:"viewport_h"`
	ScrollY       float64                `json:"scroll_y"`
	DocHeight     float64                `json:"doc_height"`
}

// DevToolsEvalResult is returned by Session.DevToolsEval.
type DevToolsEvalResult struct {
	TabID   int                    `json:"tab_id"`
	OK      bool                   `json:"ok"`
	Value   string                 `json:"value,omitempty"`
	Error   string                 `json:"error,omitempty"`
	Rev     uint64                 `json:"rev"`
	Console []content.ConsoleEntry `json:"console"`
}

// DevToolsRect is an element's CSS-pixel bounding box in document coordinates.
type DevToolsRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// DevToolsElement describes one matched DOM element with its live layout box
// and key computed styles.
type DevToolsElement struct {
	Tag      string            `json:"tag"`
	ID       string            `json:"id,omitempty"`
	Classes  string            `json:"classes,omitempty"`
	Text     string            `json:"text,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Rect     *DevToolsRect     `json:"rect,omitempty"`
	Computed map[string]string `json:"computed,omitempty"`
}

// DevToolsDOMResult is returned by Session.DevToolsDOM.
type DevToolsDOMResult struct {
	TabID    int               `json:"tab_id"`
	Selector string            `json:"selector,omitempty"`
	Total    int               `json:"total"`
	Elements []DevToolsElement `json:"elements"`
	Tree     string            `json:"tree"`
	Error    string            `json:"error,omitempty"`
}

func (s *Session) resolveDevToolsTab(tabID int) *Tab {
	if tabID > 0 {
		if t := s.TabByID(tabID); t != nil {
			return t
		}
	}
	return s.ActiveTab()
}

// DevToolsSnapshot returns console, network, storage, and layout diagnostics for tabID (0 = active tab).
func (s *Session) DevToolsSnapshot(tabID int) DevToolsState {
	t := s.resolveDevToolsTab(tabID)
	out := DevToolsState{
		BuildCommit:  currentBuildCommit(),
		Console:      []content.ConsoleEntry{},
		Network:      []content.NetworkEntry{},
		Cookies:      map[string]string{},
		LocalStorage: map[string]string{},
		ViewportW:    s.cssW,
		ViewportH:    s.cssH,
	}
	if t == nil {
		return out
	}
	out.TabID = t.ID
	out.URL = t.url()
	out.Title = t.title()
	out.ScrollY = t.ScrollY
	out.DocHeight = t.DocH
	if t.Box != nil {
		out.LayoutBoxes = countBoxes(t.Box)
	}
	p := t.Page
	if p == nil {
		return out
	}
	rev, _, _ := p.TelemetrySummary()
	out.Rev = rev
	out.Origin = p.Origin()
	out.Console = p.ConsoleSnapshot()
	if out.Console == nil {
		out.Console = []content.ConsoleEntry{}
	}
	out.Network = p.NetworkSnapshot()
	if out.Network == nil {
		out.Network = []content.NetworkEntry{}
	}
	if len(p.Warnings) > 0 {
		out.Warnings = append([]string(nil), p.Warnings...)
	}
	out.Cookies = p.CookiesSnapshot()
	out.LocalStorage = p.LocalStorageSnapshot()
	out.ScriptsRun = p.ScriptsRun
	out.JSErrorCount = len(p.JSErrors)
	if p.Doc != nil {
		p.Doc.Walk(func(*dom.Node) { out.DOMNodes++ })
	}
	return out
}

// DevToolsEval evaluates JavaScript in tabID (0 = active tab), refreshes
// layout/paint if the DOM or styles mutated, and returns the formatted result.
func (s *Session) DevToolsEval(tabID int, expr string) DevToolsEvalResult {
	t := s.resolveDevToolsTab(tabID)
	if t == nil || t.Page == nil {
		return DevToolsEvalResult{OK: false, Error: "no active page"}
	}
	val, err := t.Page.EvalConsole(expr)
	s.consumePageEffects(t)
	rev, _, _ := t.Page.TelemetrySummary()
	t.lastDevToolsRev = rev
	s.dirtyState = true
	res := DevToolsEvalResult{
		TabID:   t.ID,
		OK:      err == nil,
		Value:   val,
		Rev:     rev,
		Console: t.Page.ConsoleSnapshot(),
	}
	if err != nil {
		res.Error = err.Error()
	}
	if res.Console == nil {
		res.Console = []content.ConsoleEntry{}
	}
	return res
}

// DevToolsClear clears recorded console and/or network entries for tabID.
// target may be "console", "network", or "all" (default).
func (s *Session) DevToolsClear(tabID int, target string) {
	t := s.resolveDevToolsTab(tabID)
	if t == nil || t.Page == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "console":
		t.Page.ClearConsole()
	case "network":
		t.Page.ClearNetwork()
	default:
		t.Page.ClearConsole()
		t.Page.ClearNetwork()
	}
	rev, _, _ := t.Page.TelemetrySummary()
	t.lastDevToolsRev = rev
	s.dirtyState = true
}

// DevToolsDOM inspects the live DOM tree and optionally queries elements
// matching a CSS selector, returning their layout rects and key computed styles.
func (s *Session) DevToolsDOM(tabID int, selector string, limit int) DevToolsDOMResult {
	t := s.resolveDevToolsTab(tabID)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := DevToolsDOMResult{
		Selector: strings.TrimSpace(selector),
		Elements: []DevToolsElement{},
	}
	if t == nil || t.Page == nil || t.Page.Doc == nil {
		out.Error = "no loaded document"
		return out
	}
	out.TabID = t.ID

	boxIndex := map[*dom.Node]*layout.Box{}
	if t.Box != nil {
		indexBoxes(t.Box, boxIndex)
	}

	if out.Selector != "" {
		sels, err := css.ParseSelectors(out.Selector)
		if err != nil {
			out.Error = "invalid selector: " + err.Error()
			return out
		}
		var matched []*dom.Node
		t.Page.Doc.Walk(func(n *dom.Node) {
			if n.Type == dom.TypeElement && css.MatchAny(sels, n) {
				matched = append(matched, n)
			}
		})
		out.Total = len(matched)
		for i := 0; i < len(matched) && i < limit; i++ {
			out.Elements = append(out.Elements, describeElement(matched[i], t.Page.Styles, boxIndex))
		}
		var sb strings.Builder
		for i := 0; i < len(matched) && i < 20; i++ {
			writeDOMTree(&sb, matched[i], 0, 3, new(int), 120)
		}
		out.Tree = sb.String()
		return out
	}

	// No selector: summarize interesting interactive/structural elements and dump DOM tree.
	var sb strings.Builder
	root := t.Page.Doc.First("html")
	if root == nil {
		root = t.Page.Doc
	}
	written := 0
	writeDOMTree(&sb, root, 0, 12, &written, 250)
	out.Tree = sb.String()

	var interactive []*dom.Node
	t.Page.Doc.Walk(func(n *dom.Node) {
		if n.Type != dom.TypeElement {
			return
		}
		switch n.Tag {
		case "a", "button", "input", "textarea", "select", "form", "iframe", "h1", "h2":
			interactive = append(interactive, n)
		default:
			if n.Get("role") == "button" || n.Get("id") != "" {
				interactive = append(interactive, n)
			}
		}
	})
	out.Total = len(interactive)
	for i := 0; i < len(interactive) && i < limit; i++ {
		out.Elements = append(out.Elements, describeElement(interactive[i], t.Page.Styles, boxIndex))
	}
	return out
}

// DevToolsReport generates a compact, paste-ready Markdown diagnostics bundle
// containing build commit, URL, console errors/logs, network failures/requests,
// and DOM/layout stats.
func (s *Session) DevToolsReport(tabID int) string {
	st := s.DevToolsSnapshot(tabID)
	var b strings.Builder
	fmt.Fprintf(&b, "## ChromiumGo Diagnostics\n")
	if st.BuildCommit != "" {
		fmt.Fprintf(&b, "- **Commit:** `%s`\n", st.BuildCommit)
	}
	fmt.Fprintf(&b, "- **URL:** %s\n", st.URL)
	fmt.Fprintf(&b, "- **Title:** %s\n", st.Title)
	fmt.Fprintf(&b, "- **Viewport:** %dx%d (scrollY=%.0f, docH=%.0f)\n", st.ViewportW, st.ViewportH, st.ScrollY, st.DocHeight)
	fmt.Fprintf(&b, "- **Stats:** DOM=%d nodes, Layout=%d boxes, Scripts=%d, JSErrors=%d, Console=%d, Network=%d\n",
		st.DOMNodes, st.LayoutBoxes, st.ScriptsRun, st.JSErrorCount, len(st.Console), len(st.Network))

	// Console errors & recent entries
	var errs []content.ConsoleEntry
	for _, c := range st.Console {
		if c.Level == "error" || c.Level == "warn" {
			errs = append(errs, c)
		}
	}
	if len(errs) > 0 {
		fmt.Fprintf(&b, "\n### Console Errors & Warnings (%d)\n```\n", len(errs))
		start := 0
		if len(errs) > 30 {
			start = len(errs) - 30
		}
		for _, c := range errs[start:] {
			fmt.Fprintf(&b, "[%s] %s\n", c.Level, singleLine(c.Text, 300))
		}
		b.WriteString("```\n")
	} else if len(st.Console) > 0 {
		fmt.Fprintf(&b, "\n### Recent Console (%d)\n```\n", len(st.Console))
		start := 0
		if len(st.Console) > 15 {
			start = len(st.Console) - 15
		}
		for _, c := range st.Console[start:] {
			fmt.Fprintf(&b, "[%s] %s\n", c.Level, singleLine(c.Text, 240))
		}
		b.WriteString("```\n")
	}

	// Network requests (prioritize errors + fetch/document requests)
	if len(st.Network) > 0 {
		fmt.Fprintf(&b, "\n### Network (%d requests)\n```\n", len(st.Network))
		shown := 0
		for _, n := range st.Network {
			if shown >= 35 {
				fmt.Fprintf(&b, "... +%d more requests\n", len(st.Network)-shown)
				break
			}
			line := fmt.Sprintf("[%s] %s %d %dms %dB %s", n.Kind, n.Method, n.Status, n.DurationMS, n.Bytes, singleLine(n.URL, 160))
			if n.Error != "" {
				line += " ERR=" + singleLine(n.Error, 120)
			}
			b.WriteString(line + "\n")
			if (n.Status >= 400 || n.Error != "") && n.ResBody != "" {
				fmt.Fprintf(&b, "  res: %s\n", singleLine(n.ResBody, 240))
			}
			shown++
		}
		b.WriteString("```\n")
	}

	if len(st.Warnings) > 0 {
		fmt.Fprintf(&b, "\n### Warnings (%d)\n```\n", len(st.Warnings))
		for i, w := range st.Warnings {
			if i >= 15 {
				fmt.Fprintf(&b, "... +%d more\n", len(st.Warnings)-i)
				break
			}
			b.WriteString(singleLine(w, 220) + "\n")
		}
		b.WriteString("```\n")
	}
	return b.String()
}

func countBoxes(b *layout.Box) int {
	if b == nil {
		return 0
	}
	n := 1
	for _, c := range b.Children {
		n += countBoxes(c)
	}
	return n
}

func indexBoxes(b *layout.Box, m map[*dom.Node]*layout.Box) {
	if b == nil {
		return
	}
	if b.Node != nil {
		if _, exists := m[b.Node]; !exists {
			m[b.Node] = b
		}
	}
	for _, c := range b.Children {
		indexBoxes(c, m)
	}
}

func describeElement(n *dom.Node, styles map[*dom.Node]*css.Style, boxes map[*dom.Node]*layout.Box) DevToolsElement {
	el := DevToolsElement{
		Tag:     n.Tag,
		ID:      n.Get("id"),
		Classes: strings.TrimSpace(n.Get("class")),
		Text:    singleLine(n.TextContent(), 100),
	}
	if len(n.Attr) > 0 {
		el.Attrs = make(map[string]string, len(n.Attr))
		for k, v := range n.Attr {
			if len(v) > 120 {
				v = v[:120] + "…"
			}
			el.Attrs[k] = v
		}
	}
	if b := boxes[n]; b != nil {
		el.Rect = &DevToolsRect{
			X: math.Round(b.X*10) / 10,
			Y: math.Round(b.Y*10) / 10,
			W: math.Round(b.W*10) / 10,
			H: math.Round(b.H*10) / 10,
		}
	}
	if st := styles[n]; st != nil {
		comp := map[string]string{
			"display":  st.Display,
			"position": st.Position,
			"fontSize": fmt.Sprintf("%.1fpx", st.FontSize),
			"color":    formatRGBA(st.Color),
		}
		if st.Background.A > 0 {
			comp["background"] = formatRGBA(st.Background)
		}
		if st.Visibility != "" && st.Visibility != "visible" {
			comp["visibility"] = st.Visibility
		}
		if st.PointerEvents != "" && st.PointerEvents != "auto" {
			comp["pointerEvents"] = st.PointerEvents
		}
		if st.HasZIndex {
			comp["zIndex"] = fmt.Sprintf("%d", st.ZIndex)
		}
		if st.Opacity < 1 {
			comp["opacity"] = fmt.Sprintf("%.2f", st.Opacity)
		}
		el.Computed = comp
	}
	return el
}

func formatRGBA(c color.NRGBA) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%.2f)", c.R, c.G, c.B, float64(c.A)/255.0)
}

func singleLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxLen {
		return s[:maxLen] + "…"
	}
	return s
}

func writeDOMTree(sb *strings.Builder, n *dom.Node, depth, maxDepth int, count *int, maxNodes int) {
	if n == nil || *count >= maxNodes {
		return
	}
	indent := strings.Repeat("  ", depth)
	switch n.Type {
	case dom.TypeDocument:
		for _, c := range n.Children {
			writeDOMTree(sb, c, depth, maxDepth, count, maxNodes)
		}
	case dom.TypeText:
		txt := singleLine(n.Text, 80)
		if txt == "" {
			return
		}
		*count++
		fmt.Fprintf(sb, "%s%q\n", indent, txt)
	case dom.TypeElement:
		if n.Tag == "script" || n.Tag == "style" {
			*count++
			if src := n.Get("src"); src != "" {
				fmt.Fprintf(sb, "%s<%s src=%q />\n", indent, n.Tag, singleLine(src, 80))
			} else {
				fmt.Fprintf(sb, "%s<%s>…(%d chars)</%s>\n", indent, n.Tag, len(n.TextContent()), n.Tag)
			}
			return
		}
		*count++
		fmt.Fprintf(sb, "%s<%s", indent, n.Tag)
		if len(n.Attr) > 0 {
			keys := make([]string, 0, len(n.Attr))
			vals := make(map[string]string, len(n.Attr))
			for k, v := range n.Attr {
				if k == "style" && len(v) > 60 {
					vals[k] = v[:60] + "…"
				} else {
					vals[k] = singleLine(v, 60)
				}
				keys = append(keys, k)
			}
			sort.Strings(keys)
			shown := 0
			for _, k := range keys {
				if shown >= 5 {
					break
				}
				fmt.Fprintf(sb, " %s=%q", k, vals[k])
				shown++
			}
		}
		if len(n.Children) == 0 {
			sb.WriteString(" />\n")
			return
		}
		if depth >= maxDepth {
			fmt.Fprintf(sb, ">…(%d children)</%s>\n", len(n.Children), n.Tag)
			return
		}
		sb.WriteString(">\n")
		for _, c := range n.Children {
			if *count >= maxNodes {
				fmt.Fprintf(sb, "%s  …(truncated)\n", indent)
				break
			}
			writeDOMTree(sb, c, depth+1, maxDepth, count, maxNodes)
		}
		fmt.Fprintf(sb, "%s</%s>\n", indent, n.Tag)
	}
}
