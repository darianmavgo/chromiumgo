package content

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/skia"
	"github.com/darianmavgo/chromiumgo/v8/js"
)

// ConsoleEntry records one console.* call, REPL input/result, or uncaught error.
type ConsoleEntry struct {
	ID    int    `json:"id"`
	Time  int64  `json:"time_ms"`
	Level string `json:"level"` // "log", "info", "warn", "error", "debug", "eval", "result"
	Text  string `json:"text"`
}

// NetworkEntry records one HTTP/resource/fetch request performed for the page.
type NetworkEntry struct {
	ID         int    `json:"id"`
	Time       int64  `json:"time_ms"`
	Kind       string `json:"kind"` // "document", "fetch", "script", "stylesheet", "image", "iframe"
	Method     string `json:"method"`
	URL        string `json:"url"`
	Status     int    `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Bytes      int    `json:"bytes"`
	Error      string `json:"error,omitempty"`
	ReqBody    string `json:"req_body,omitempty"`
	ResBody    string `json:"res_body,omitempty"`
}

const (
	maxConsoleEntries = 500
	maxNetworkEntries = 300
)

func previewText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "…(truncated)"
}

// AddConsole appends a console entry and bumps DevToolsRev.
func (p *Page) AddConsole(level, text string) {
	if p == nil {
		return
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	p.nextConsoleID++
	p.Console = append(p.Console, ConsoleEntry{
		ID:    p.nextConsoleID,
		Time:  time.Now().UnixMilli(),
		Level: level,
		Text:  text,
	})
	if len(p.Console) > maxConsoleEntries {
		p.Console = append([]ConsoleEntry(nil), p.Console[len(p.Console)-maxConsoleEntries:]...)
	}
	p.DevToolsRev++
}

// AddNetwork appends a network request entry and bumps DevToolsRev.
func (p *Page) AddNetwork(e NetworkEntry) {
	if p == nil {
		return
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	p.nextNetworkID++
	e.ID = p.nextNetworkID
	if e.Time == 0 {
		e.Time = time.Now().UnixMilli()
	}
	p.Network = append(p.Network, e)
	if len(p.Network) > maxNetworkEntries {
		p.Network = append([]NetworkEntry(nil), p.Network[len(p.Network)-maxNetworkEntries:]...)
	}
	p.DevToolsRev++
}

// PrependNetwork inserts a network entry (such as the initial document fetch) at the front.
func (p *Page) PrependNetwork(e NetworkEntry) {
	if p == nil {
		return
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	p.nextNetworkID++
	e.ID = p.nextNetworkID
	if e.Time == 0 {
		e.Time = time.Now().UnixMilli()
	}
	p.Network = append([]NetworkEntry{e}, p.Network...)
	if len(p.Network) > maxNetworkEntries {
		p.Network = p.Network[:maxNetworkEntries]
	}
	p.DevToolsRev++
}

// ClearConsole removes recorded console entries and bumps DevToolsRev.
func (p *Page) ClearConsole() {
	if p == nil {
		return
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	p.Console = nil
	p.DevToolsRev++
}

// ClearNetwork removes recorded network entries and bumps DevToolsRev.
func (p *Page) ClearNetwork() {
	if p == nil {
		return
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	p.Network = nil
	p.DevToolsRev++
}

// ConsoleSnapshot returns a copy of all recorded console entries.
func (p *Page) ConsoleSnapshot() []ConsoleEntry {
	if p == nil {
		return nil
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	out := make([]ConsoleEntry, len(p.Console))
	copy(out, p.Console)
	return out
}

// NetworkSnapshot returns a copy of all recorded network entries.
func (p *Page) NetworkSnapshot() []NetworkEntry {
	if p == nil {
		return nil
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	out := make([]NetworkEntry, len(p.Network))
	copy(out, p.Network)
	return out
}

// TelemetrySummary returns the current DevTools revision plus error counts for toolbar badges.
func (p *Page) TelemetrySummary() (rev uint64, consoleErrs int, netErrs int) {
	if p == nil {
		return 0, 0, 0
	}
	p.devtoolsMu.Lock()
	defer p.devtoolsMu.Unlock()
	for _, c := range p.Console {
		if c.Level == "error" {
			consoleErrs++
		}
	}
	for _, n := range p.Network {
		if n.Error != "" || n.Status >= 400 {
			netErrs++
		}
	}
	return p.DevToolsRev, consoleErrs, netErrs
}

// Origin returns the page's scheme://host origin, if any.
func (p *Page) Origin() string {
	if p == nil {
		return ""
	}
	return p.origin
}

// CookiesSnapshot returns visible document cookies as key -> value pairs.
func (p *Page) CookiesSnapshot() map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	if p.fetcher != nil && p.fetcher.Cookies != nil && p.Base != nil {
		raw := p.fetcher.Cookies.DocumentCookie(p.Base)
		for _, part := range strings.Split(raw, ";") {
			part = strings.TrimSpace(part)
			if k, v, ok := strings.Cut(part, "="); ok {
				out[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		return out
	}
	for k, v := range p.cookies {
		out[k] = v
	}
	return out
}

// LocalStorageSnapshot returns origin-scoped localStorage entries.
func (p *Page) LocalStorageSnapshot() map[string]string {
	out := map[string]string{}
	if p == nil {
		return out
	}
	if p.store != nil && p.origin != "" {
		if m, err := p.store.StorageList(p.ctxOrBG(), p.origin); err == nil {
			return m
		}
	}
	for k, v := range p.localStorage {
		out[k] = v
	}
	return out
}

// isExecutableScript reports whether a <script> element holds JavaScript.
func isExecutableScript(n *dom.Node) bool {
	if n == nil || n.Type != dom.TypeElement || n.Tag != "script" {
		return false
	}
	t := strings.ToLower(strings.TrimSpace(n.Get("type")))
	if i := strings.IndexByte(t, ';'); i >= 0 {
		t = strings.TrimSpace(t[:i])
	}
	switch t {
	case "", "text/javascript", "application/javascript", "application/x-javascript",
		"text/ecmascript", "application/ecmascript", "module":
		return true
	}
	return false
}

func hasExecutableScripts(doc *dom.Node) bool {
	found := false
	doc.Walk(func(n *dom.Node) {
		if !found && isExecutableScript(n) {
			found = true
		}
	})
	return found
}

// Close releases the page's JavaScript runtime if one was started.
func (p *Page) Close() error {
	if p != nil && p.Runtime != nil {
		err := p.Runtime.Close()
		p.Runtime = nil
		return err
	}
	return nil
}

// EnsureJS starts the page's JavaScript runtime and runs the DOM/BOM prelude
// if it has not been started yet.
func (p *Page) EnsureJS() error {
	if p.Runtime != nil {
		return nil
	}
	rt, err := js.New(js.Options{
		Virtual: !p.wallClock,
		Console: func(level, msg string) {
			p.AddConsole(level, msg)
		},
	})
	if err != nil {
		return err
	}
	p.Runtime = rt
	p.JSDOM = js.BindDOM(rt, p.Doc, p)
	if p.cookies == nil {
		p.cookies = map[string]string{}
	}
	if p.localStorage == nil {
		p.localStorage = map[string]string{}
	}
	if p.viewportW <= 0 {
		p.viewportW = DefaultViewport
	}
	if p.viewportH <= 0 {
		p.viewportH = 600
	}
	if err := rt.Register("__host", p.hostCall); err != nil {
		rt.Close()
		p.Runtime = nil
		return err
	}
	if err := rt.RunPrelude(); err != nil {
		rt.Close()
		p.Runtime = nil
		return err
	}
	return nil
}

// Eval runs src in the page's JavaScript runtime and refreshes styles if the DOM changed.
func (p *Page) Eval(src, name string) error {
	if err := p.EnsureJS(); err != nil {
		return err
	}
	err := p.Runtime.Eval(src, name)
	if err != nil {
		p.JSErrors = append(p.JSErrors, err)
	}
	if p.stylesDirty {
		p.RefreshStyles()
	}
	return err
}

// EvalConsole executes a DevTools console expression, logs both the input and
// formatted output (or error) to the page's console, and refreshes styles if mutated.
func (p *Page) EvalConsole(expr string) (string, error) {
	p.AddConsole("eval", expr)
	if err := p.EnsureJS(); err != nil {
		p.AddConsole("error", err.Error())
		return "", err
	}
	val, err := p.Runtime.EvalValue(expr, "devtools-console")
	if err != nil {
		p.JSErrors = append(p.JSErrors, err)
		return "", err
	}
	p.AddConsole("result", val)
	if p.stylesDirty {
		p.RefreshStyles()
	}
	return val, nil
}

// RefreshStyles recomputes CSS styles from current <style> and <link> elements.
func (p *Page) RefreshStyles() {
	if p.ruleSet == nil || p.sheetsDirty {
		order := 0
		rules := css.Parse(css.UserAgent, css.OriginUA, &order)
		for _, sheet := range p.sheets {
			rules = append(rules, css.Parse(sheet, css.OriginAuthor, &order)...)
		}
		p.ruleSet = css.NewRuleSet(rules)
		p.sheetsDirty = false
	}
	p.Styles = p.ruleSet.Apply(p.Doc)
	p.stylesDirty = false
	p.boxDirty = true
}

func (p *Page) runDocumentScripts(ctx context.Context, settle time.Duration) error {
	if err := p.EnsureJS(); err != nil {
		return err
	}
	p.ctx = ctx
	var scripts []*dom.Node
	p.Doc.Walk(func(n *dom.Node) {
		if isExecutableScript(n) {
			scripts = append(scripts, n)
		}
	})
	p.Runtime.Eval(`globalThis.__readyState = "loading";`, "readyState")
	for i, s := range scripts {
		if ctx.Err() != nil {
			break
		}
		p.executeScriptNode(ctx, s, fmt.Sprintf("script#%d", i))
	}
	p.Runtime.Eval(`
		globalThis.__readyState = "interactive";
		document.dispatchEvent(new Event("readystatechange"));
		document.dispatchEvent(new Event("DOMContentLoaded", { bubbles: true }));
		globalThis.__readyState = "complete";
		document.dispatchEvent(new Event("readystatechange"));
		window.dispatchEvent(new Event("load"));
	`, "lifecycle")

	if settle <= 0 {
		settle = 150 * time.Millisecond
	}
	_ = p.Runtime.Settle(ctx, settle, 2*time.Second)
	p.JSErrors = append(p.JSErrors[:0], p.Runtime.Errors()...)
	if p.stylesDirty {
		p.RefreshStyles()
	}
	return nil
}

func (p *Page) executeScriptNode(ctx context.Context, s *dom.Node, fallbackName string) {
	if p.Runtime == nil || s == nil {
		return
	}
	id := p.JSDOM.ID(s)
	_, _ = p.Runtime.Call("__markStarted", id)

	srcAttr := strings.TrimSpace(s.Get("src"))
	var code string
	name := fallbackName
	if srcAttr != "" {
		if p.skipExternalScripts {
			return
		}
		start := time.Now()
		b, err := readRef(ctx, p.Base, srcAttr, p.fetcher)
		dur := time.Since(start)
		resolved := srcAttr
		if p.Base != nil {
			if u, perr := url.Parse(srcAttr); perr == nil {
				resolved = p.Base.ResolveReference(u).String()
			}
		}
		if err != nil {
			p.AddNetwork(NetworkEntry{
				Kind:       "script",
				Method:     "GET",
				URL:        resolved,
				Status:     0,
				DurationMS: dur.Milliseconds(),
				Error:      err.Error(),
			})
			p.Warnings = append(p.Warnings, fmt.Sprintf("script %s: %v", srcAttr, err))
			_, _ = p.Runtime.Call("__loaded", id, false)
			return
		}
		p.AddNetwork(NetworkEntry{
			Kind:       "script",
			Method:     "GET",
			URL:        resolved,
			Status:     200,
			DurationMS: dur.Milliseconds(),
			Bytes:      len(b),
		})
		code = string(b)
		name = srcAttr
	} else {
		code = s.TextContent()
	}
	if strings.TrimSpace(code) == "" {
		if srcAttr != "" {
			_, _ = p.Runtime.Call("__loaded", id, true)
		}
		return
	}
	p.Runtime.Eval(fmt.Sprintf(`globalThis.__currentScript = __wrap(%d); void 0;`, id), "")
	p.ScriptsRun++
	if err := p.Runtime.Eval(code, name); err != nil {
		p.Warnings = append(p.Warnings, fmt.Sprintf("script-err(%s): %v", name, err))
	}
	p.Runtime.Eval(`globalThis.__currentScript = null; void 0;`, "")
	if srcAttr != "" {
		_, _ = p.Runtime.Call("__loaded", id, true)
	}
}

// ---- js.Host implementation -------------------------------------------------

func (p *Page) ensureBox() *layout.Box {
	if p.stylesDirty || p.Styles == nil {
		p.RefreshStyles()
	}
	w := p.viewportW
	if w <= 0 {
		w = DefaultViewport
	}
	if p.boxDirty || p.lastBox == nil || p.lastWidth != w {
		p.lastBox = layout.Layout(p.Doc, p.Styles, p.Replaced, p.fonts, w)
		p.lastWidth = w
		p.boxDirty = false
	}
	return p.lastBox
}

func findBoxForNode(b *layout.Box, target *dom.Node) *layout.Box {
	if b == nil || target == nil {
		return nil
	}
	if b.Node == target {
		return b
	}
	for _, c := range b.Children {
		if f := findBoxForNode(c, target); f != nil {
			return f
		}
	}
	return nil
}

// Rect returns the border box of n relative to the viewport.
func (p *Page) Rect(n *dom.Node) (x, y, w, h float64, ok bool) {
	b := findBoxForNode(p.ensureBox(), n)
	if b == nil {
		return 0, 0, 0, 0, false
	}
	return b.X - p.scrollX, b.Y - p.scrollY, b.W, b.H, true
}

// ComputedStyle returns a computed CSS property string for n.
func (p *Page) ComputedStyle(n *dom.Node, prop string) string {
	if p.stylesDirty || p.Styles == nil {
		p.RefreshStyles()
	}
	st := p.Styles[n]
	if st == nil {
		st = css.Initial()
	}
	switch strings.ToLower(prop) {
	case "display":
		return st.Display
	case "color":
		return fmt.Sprintf("rgb(%d, %d, %d)", st.Color.R, st.Color.G, st.Color.B)
	case "background-color":
		if st.Background.A == 0 {
			return "rgba(0, 0, 0, 0)"
		}
		return fmt.Sprintf("rgb(%d, %d, %d)", st.Background.R, st.Background.G, st.Background.B)
	case "font-size":
		return fmt.Sprintf("%gpx", st.FontSize)
	case "font-weight":
		return strconv.Itoa(st.FontWeight)
	case "font-style":
		return st.FontStyle
	case "font-family":
		return st.FontFamily
	case "text-align":
		return st.TextAlign
	case "white-space":
		return st.WhiteSpace
	case "width":
		if st.Width.Unit == css.UnitPx {
			return fmt.Sprintf("%gpx", st.Width.Value)
		}
		if _, _, w, _, ok := p.Rect(n); ok {
			return fmt.Sprintf("%gpx", w)
		}
		return "auto"
	case "height":
		if st.Height.Unit == css.UnitPx {
			return fmt.Sprintf("%gpx", st.Height.Value)
		}
		if _, _, _, h, ok := p.Rect(n); ok {
			return fmt.Sprintf("%gpx", h)
		}
		return "auto"
	}
	return ""
}

// Viewport returns the viewport size and scroll offset.
func (p *Page) Viewport() (w, h, scrollX, scrollY float64) {
	w, h = p.viewportW, p.viewportH
	if w <= 0 {
		w = DefaultViewport
	}
	if h <= 0 {
		h = 600
	}
	return w, h, p.scrollX, p.scrollY
}

// ScrollTo updates the page scroll offset.
func (p *Page) ScrollTo(x, y float64) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	p.scrollX, p.scrollY = x, y
}

// Changed marks style and layout stale after a DOM mutation.
func (p *Page) Changed() {
	p.stylesDirty = true
	p.boxDirty = true
}

// ---- __host bridge ----------------------------------------------------------

func (p *Page) hostCall(a []any) (any, error) {
	if len(a) == 0 {
		return nil, nil
	}
	op := fmt.Sprint(a[0])
	switch op {
	case "url":
		return p.URL, nil
	case "userAgent":
		if p.fetcher != nil && p.fetcher.UserAgent != "" {
			return p.fetcher.UserAgent, nil
		}
		return "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 ChromiumGo/0.1", nil
	case "referrer":
		return "", nil
	case "cookie":
		if p.fetcher != nil && p.fetcher.Cookies != nil && p.Base != nil {
			return p.fetcher.Cookies.DocumentCookie(p.Base), nil
		}
		var parts []string
		for k, v := range p.cookies {
			parts = append(parts, k+"="+v)
		}
		return strings.Join(parts, "; "), nil
	case "setCookie":
		if len(a) > 1 {
			raw := fmt.Sprint(a[1])
			if p.fetcher != nil && p.fetcher.Cookies != nil && p.Base != nil {
				p.fetcher.Cookies.SetDocumentCookie(p.Base, raw)
				return nil, nil
			}
			if semi := strings.IndexByte(raw, ';'); semi >= 0 {
				raw = raw[:semi]
			}
			if k, v, ok := strings.Cut(strings.TrimSpace(raw), "="); ok {
				p.cookies[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		return nil, nil
	case "storageGet":
		if len(a) > 1 {
			k := fmt.Sprint(a[1])
			if p.store != nil && p.origin != "" {
				if v, ok, err := p.store.StorageGet(p.ctxOrBG(), p.origin, k); err == nil && ok {
					return v, nil
				}
				return nil, nil
			}
			if v, ok := p.localStorage[k]; ok {
				return v, nil
			}
		}
		return nil, nil
	case "storageSet":
		if len(a) > 2 {
			k, v := fmt.Sprint(a[1]), fmt.Sprint(a[2])
			if p.store != nil && p.origin != "" {
				_ = p.store.StorageSet(p.ctxOrBG(), p.origin, k, v)
				return nil, nil
			}
			p.localStorage[k] = v
		}
		return nil, nil
	case "storageDel":
		if len(a) > 1 {
			k := fmt.Sprint(a[1])
			if p.store != nil && p.origin != "" {
				_ = p.store.StorageDelete(p.ctxOrBG(), p.origin, k)
				return nil, nil
			}
			delete(p.localStorage, k)
		}
		return nil, nil
	case "storageClear":
		if p.store != nil && p.origin != "" {
			_ = p.store.StorageClear(p.ctxOrBG(), p.origin)
			return nil, nil
		}
		p.localStorage = map[string]string{}
		return nil, nil
	case "imageSize":
		if len(a) > 1 {
			n := p.JSDOM.Node(toIntAny(a[1]))
			if img, ok := p.Replaced[n]; ok && img != nil {
				b := img.Bounds()
				return []any{b.Dx(), b.Dy()}, nil
			}
		}
		return nil, nil
	case "script":
		if len(a) > 1 {
			n := p.JSDOM.Node(toIntAny(a[1]))
			if isExecutableScript(n) {
				srcAttr := strings.TrimSpace(n.Get("src"))
				if srcAttr == "" {
					p.executeScriptNode(p.ctxOrBG(), n, "dynamic-script")
				} else if !p.skipExternalScripts {
					id := p.JSDOM.ID(n)
					_, _ = p.Runtime.Call("__markStarted", id)
					ctx := p.ctxOrBG()
					base := p.Base
					fetcher := p.fetcher
					p.Runtime.Begin()
					start := time.Now()
					go func() {
						b, err := readRef(ctx, base, srcAttr, fetcher)
						dur := time.Since(start)
						resolved := srcAttr
						if base != nil {
							if u, perr := url.Parse(srcAttr); perr == nil {
								resolved = base.ResolveReference(u).String()
							}
						}
						p.Runtime.Post(func() {
							defer p.Runtime.Done()
							if err != nil {
								p.AddNetwork(NetworkEntry{
									Kind:       "script",
									Method:     "GET",
									URL:        resolved,
									Status:     0,
									DurationMS: dur.Milliseconds(),
									Error:      err.Error(),
								})
								p.Warnings = append(p.Warnings, fmt.Sprintf("script %s: %v", srcAttr, err))
								_, _ = p.Runtime.Call("__loaded", id, false)
								return
							}
							p.AddNetwork(NetworkEntry{
								Kind:       "script",
								Method:     "GET",
								URL:        resolved,
								Status:     200,
								DurationMS: dur.Milliseconds(),
								Bytes:      len(b),
							})
							code := string(b)
							if strings.TrimSpace(code) != "" {
								p.Runtime.Eval(fmt.Sprintf(`globalThis.__currentScript = __wrap(%d); void 0;`, id), "")
								p.ScriptsRun++
								if eerr := p.Runtime.Eval(code, srcAttr); eerr != nil {
									p.Warnings = append(p.Warnings, fmt.Sprintf("script-err(%s): %v", srcAttr, eerr))
								}
								p.Runtime.Eval(`globalThis.__currentScript = null; void 0;`, "")
							}
							_, _ = p.Runtime.Call("__loaded", id, true)
						})
					}()
				}
			}
		}
		return nil, nil
	case "resource":
		if len(a) > 1 {
			n := p.JSDOM.Node(toIntAny(a[1]))
			if n != nil {
				switch n.Tag {
				case "style":
					p.sheets = append(p.sheets, n.TextContent())
					p.sheetsDirty = true
					p.stylesDirty = true
				case "link":
					if hasWord(n.Get("rel"), "stylesheet") && n.Get("href") != "" && p.fetcher != nil {
						if b, err := readRef(p.ctxOrBG(), p.Base, n.Get("href"), p.fetcher); err == nil {
							p.sheets = append(p.sheets, string(b))
							p.sheetsDirty = true
							p.stylesDirty = true
						}
					}
				case "img":
					if src := n.Get("src"); src != "" && p.fetcher != nil {
						if b, err := readRef(p.ctxOrBG(), p.Base, src, p.fetcher); err == nil {
							if img, _, err := skia.Decode(b); err == nil {
								p.Replaced[n] = img
								p.boxDirty = true
							}
						}
					}
				case "iframe":
					p.handleIframeResource(n)
				}
			}
		}
		return nil, nil
	case "canvas":
		return p.handleCanvasOp(a[1:]), nil
	case "fetch":
		if len(a) < 5 {
			return false, nil
		}
		id := toIntAny(a[1])
		method := strings.ToUpper(strings.TrimSpace(fmt.Sprint(a[2])))
		if method == "" {
			method = http.MethodGet
		}
		reqURL := fmt.Sprint(a[3])
		hdrJSON := fmt.Sprint(a[4])
		var bodyBytes []byte
		if len(a) > 5 && a[5] != nil {
			if s := fmt.Sprint(a[5]); s != "" {
				bodyBytes = []byte(s)
			}
		}
		u, err := url.Parse(reqURL)
		if err != nil {
			p.Runtime.Post(func() {
				_, _ = p.Runtime.Call("__fetchDone", id, false, 0, "", "", err.Error())
			})
			return true, nil
		}
		if p.Base != nil {
			u = p.Base.ResolveReference(u)
		}
		if u.Scheme == "file" && p.Base != nil && (p.Base.Scheme == "http" || p.Base.Scheme == "https") {
			p.Runtime.Post(func() {
				_, _ = p.Runtime.Call("__fetchDone", id, false, 0, "", "", "blocked file URL from http(s)")
			})
			return true, nil
		}
		if p.fetcher == nil {
			return false, nil
		}
		reqHeader := make(http.Header)
		if hdrJSON != "" && hdrJSON != "{}" {
			var parsed map[string]string
			if err := json.Unmarshal([]byte(hdrJSON), &parsed); err == nil {
				for k, v := range parsed {
					reqHeader.Set(k, v)
				}
			}
		}
		if p.Base != nil && (p.Base.Scheme == "http" || p.Base.Scheme == "https") {
			if reqHeader.Get("Referer") == "" {
				reqHeader.Set("Referer", p.Base.String())
			}
			if method != http.MethodGet && method != http.MethodHead && reqHeader.Get("Origin") == "" {
				reqHeader.Set("Origin", p.Base.Scheme+"://"+p.Base.Host)
			}
		}
		ctx := p.ctxOrBG()
		resolvedURL := u.String()
		reqPreview := previewText(string(bodyBytes), 2048)
		start := time.Now()
		p.Runtime.Begin()
		go func() {
			res, err := p.fetcher.Do(ctx, fetch.Request{
				Method: method,
				URL:    resolvedURL,
				Header: reqHeader,
				Body:   bodyBytes,
			})
			dur := time.Since(start)
			p.Runtime.Post(func() {
				defer p.Runtime.Done()
				if err != nil && (res == nil || len(res.Body) == 0) {
					status := 0
					if res != nil {
						status = res.StatusCode
					}
					p.AddNetwork(NetworkEntry{
						Kind:       "fetch",
						Method:     method,
						URL:        resolvedURL,
						Status:     status,
						DurationMS: dur.Milliseconds(),
						Error:      err.Error(),
						ReqBody:    reqPreview,
					})
					_, _ = p.Runtime.Call("__fetchDone", id, false, 0, "", "", err.Error())
					return
				}
				errMsg := ""
				if err != nil {
					errMsg = err.Error()
				}
				finalURL := resolvedURL
				if res.URL != "" {
					finalURL = res.URL
				}
				p.AddNetwork(NetworkEntry{
					Kind:       "fetch",
					Method:     method,
					URL:        finalURL,
					Status:     res.StatusCode,
					DurationMS: dur.Milliseconds(),
					Bytes:      len(res.Body),
					Error:      errMsg,
					ReqBody:    reqPreview,
					ResBody:    previewText(string(res.Body), 4096),
				})
				hdrs := map[string]string{}
				for k, vs := range res.Header {
					if len(vs) > 0 {
						hdrs[strings.ToLower(k)] = strings.Join(vs, ", ")
					}
				}
				hb, _ := json.Marshal(hdrs)
				_, _ = p.Runtime.Call("__fetchDone", id, true, res.StatusCode, res.URL, string(hb), string(res.Body))
			})
		}()
		return true, nil
	case "navigate":
		if len(a) > 1 {
			if target := strings.TrimSpace(fmt.Sprint(a[1])); target != "" {
				p.PendingNav = target
			}
		}
		return nil, nil
	case "reload":
		p.PendingReload = true
		return nil, nil
	case "pushState", "replaceState":
		if len(a) > 1 {
			next := strings.TrimSpace(fmt.Sprint(a[1]))
			if next != "" && next != p.URL {
				p.URL = next
				if u, err := url.Parse(next); err == nil {
					p.Base = u
				}
				p.URLDirty = true
			}
		}
		return nil, nil
	}
	return nil, nil
}

// ConsumeDOMChanged reports whether JS mutated the DOM or stylesheets since the
// last layout, refreshing styles if needed and clearing the dirty flags.
func (p *Page) ConsumeDOMChanged() bool {
	if p == nil {
		return false
	}
	changed := p.stylesDirty || p.boxDirty
	if p.stylesDirty {
		p.RefreshStyles()
	}
	p.boxDirty = false
	return changed
}

func (p *Page) handleIframeResource(n *dom.Node) {
	if p == nil || n == nil || p.Runtime == nil || p.JSDOM == nil {
		return
	}
	id := p.JSDOM.ID(n)
	fireLoad := func() {
		_, _ = p.Runtime.VM().Eval(fmt.Sprintf(`(function(){ const el = __wrap(%d); if (el) el.dispatchEvent(new Event("load")); })();`, id), 0)
	}
	if srcdoc := n.Get("srcdoc"); srcdoc != "" {
		if subDoc, err := dom.ParseString(srcdoc); err == nil {
			subDoc.Walk(func(s *dom.Node) {
				if isExecutableScript(s) && strings.TrimSpace(s.Get("src")) == "" {
					if body := strings.TrimSpace(s.TextContent()); body != "" {
						_ = p.Runtime.Eval(body, "iframe-srcdoc")
					}
				}
			})
		}
		p.Runtime.Post(fireLoad)
		return
	}
	src := strings.TrimSpace(n.Get("src"))
	low := strings.ToLower(src)
	if src == "" || strings.HasPrefix(low, "about:") || strings.HasPrefix(low, "javascript:") || p.fetcher == nil {
		p.Runtime.Post(fireLoad)
		return
	}
	u, err := url.Parse(src)
	if err != nil {
		p.Runtime.Post(fireLoad)
		return
	}
	if p.Base != nil {
		u = p.Base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		p.Runtime.Post(fireLoad)
		return
	}
	sameOrigin := p.Base != nil && strings.EqualFold(u.Scheme, p.Base.Scheme) && strings.EqualFold(u.Host, p.Base.Host)
	targetURL := u.String()
	ctx := p.ctxOrBG()
	p.Runtime.Begin()
	go func() {
		res, err := p.fetcher.Get(ctx, targetURL)
		p.Runtime.Post(func() {
			defer p.Runtime.Done()
			if err == nil && res != nil && sameOrigin && len(res.Body) > 0 {
				if subDoc, perr := dom.ParseString(string(res.Body)); perr == nil {
					subDoc.Walk(func(s *dom.Node) {
						if isExecutableScript(s) && strings.TrimSpace(s.Get("src")) == "" {
							if body := strings.TrimSpace(s.TextContent()); body != "" {
								_ = p.Runtime.Eval(body, "iframe-src")
							}
						}
					})
				}
			}
			fireLoad()
		})
	}()
}

func (p *Page) ctxOrBG() context.Context {
	if p != nil && p.ctx != nil {
		return p.ctx
	}
	return context.Background()
}

func (p *Page) handleCanvasOp(args []any) any {
	if len(args) < 6 {
		return nil
	}
	sub := fmt.Sprint(args[0])
	n := p.JSDOM.Node(toIntAny(args[1]))
	if n == nil {
		return nil
	}
	img, ok := p.Replaced[n].(*image.NRGBA)
	if !ok || img == nil {
		w, h := canvasPixels(n)
		img = image.NewNRGBA(image.Rect(0, 0, w, h))
		p.Replaced[n] = img
		p.boxDirty = true
	}
	x, y, w, h := toFloatAny(args[2]), toFloatAny(args[3]), toFloatAny(args[4]), toFloatAny(args[5])
	switch sub {
	case "fillRect":
		colStr := "#000000"
		alpha := 1.0
		if len(args) > 6 {
			colStr = fmt.Sprint(args[6])
		}
		if len(args) > 7 {
			alpha = toFloatAny(args[7])
		}
		c, _, ok := css.ParseColor(colStr)
		if !ok {
			c = color.NRGBA{0, 0, 0, 255}
		}
		if alpha < 1 {
			if alpha < 0 {
				alpha = 0
			}
			c.A = uint8(math.Round(float64(c.A) * alpha))
		}
		skia.FillRect(img, x, y, w, h, c)
	case "clearRect":
		x0, y0 := max(int(math.Floor(x)), 0), max(int(math.Floor(y)), 0)
		x1, y1 := min(int(math.Ceil(x+w)), img.Bounds().Max.X), min(int(math.Ceil(y+h)), img.Bounds().Max.Y)
		for py := y0; py < y1; py++ {
			for px := x0; px < x1; px++ {
				off := img.PixOffset(px, py)
				img.Pix[off], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3] = 0, 0, 0, 0
			}
		}
	case "strokeRect":
		colStr := "#000000"
		lw := 1.0
		if len(args) > 6 {
			colStr = fmt.Sprint(args[6])
		}
		if len(args) > 7 {
			lw = toFloatAny(args[7])
		}
		if lw <= 0 {
			lw = 1
		}
		c, _, ok := css.ParseColor(colStr)
		if !ok {
			c = color.NRGBA{0, 0, 0, 255}
		}
		skia.FillRect(img, x, y, w, lw, c)
		skia.FillRect(img, x, y+h-lw, w, lw, c)
		skia.FillRect(img, x, y, lw, h, c)
		skia.FillRect(img, x+w-lw, y, lw, h, c)
	}
	return nil
}

func toIntAny(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func toFloatAny(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}
