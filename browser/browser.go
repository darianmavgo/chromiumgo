// Package browser is the interactive shell's state without a display: a
// toolbar with back, forward, reload and a URL field, session history,
// scrolling, link clicks and asynchronous loads. A window system (ui/x11)
// feeds it input and shows its frames. Chromium's chrome/browser, much smaller.
//
// A Browser is owned by one goroutine: call its methods only from there.
// Loads run on their own goroutines and come back through Loads; the owner
// passes each result to Finish.
package browser

import (
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"math"
	"net/url"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/skia"
)

// ToolbarHeight is the height of the toolbar in pixels.
const ToolbarHeight = 40

// Scroll steps in pixels.
const (
	lineStep  = 40
	wheelStep = 60
)

// Entry is one session history entry.
type Entry struct {
	URL     string
	ScrollY float64
}

// LoadResult is a finished load, to be passed to Finish.
type LoadResult struct {
	gen     int
	kind    loadKind
	request string
	page    *content.Page
	box     *layout.Box
	width   float64
	err     error
}

type loadKind int

const (
	loadNew     loadKind = iota // a new entry: drop forward history
	loadHistory                 // back/forward: keep the list, restore scroll
	loadReload                  // same entry, keep scroll
)

// Browser is the shell's state.
type Browser struct {
	fetcher *fetch.Fetcher
	ctx     context.Context
	loads   chan LoadResult
	fonts   *skia.Fonts

	w, h   int     // CSS pixels
	dw, dh int     // device pixels
	scale  float64 // device pixels per CSS pixel

	page    *content.Page
	box     *layout.Box
	boxW    float64
	docH    float64
	scrollY float64

	history []Entry
	hpos    int // index of the current entry, -1 before the first load

	gen     int
	cancel  context.CancelFunc
	loading bool
	pending Entry // the entry being loaded and how it was asked for
	pendKnd loadKind

	field urlField
	dirty bool

	// Go starts a load goroutine. It defaults to the go statement; an
	// embedder that accounts goroutines (godeep's p.Go) replaces it.
	Go func(func())
}

// New returns a browser of w×h device pixels at the given scale (device
// pixels per CSS pixel; 2 on most laptop panels). ctx bounds every load.
func New(ctx context.Context, f *fetch.Fetcher, w, h int, scale float64) *Browser {
	if scale <= 0 {
		scale = 1
	}
	if f == nil {
		f = fetch.New()
	}
	b := &Browser{
		fetcher: f,
		ctx:     ctx,
		loads:   make(chan LoadResult, 4),
		fonts:   skia.NewFonts(),
		hpos:    -1,
		scale:   scale,
		dirty:   true,
		Go:      func(fn func()) { go fn() },
	}
	b.Resize(w, h)
	return b
}

// Loads delivers finished loads; pass each one to Finish.
func (b *Browser) Loads() <-chan LoadResult { return b.loads }

// Invalidate marks the frame for redrawing (the window was exposed).
func (b *Browser) Invalidate() { b.dirty = true }

// Dirty reports whether the frame changed since the last Frame call.
func (b *Browser) Dirty() bool { return b.dirty }

// Loading reports whether a load is in flight.
func (b *Browser) Loading() bool { return b.loading }

// URL is the current entry's URL ("" before the first load).
func (b *Browser) URL() string {
	if b.hpos < 0 {
		return ""
	}
	return b.history[b.hpos].URL
}

// Title is the page title, or its URL when it has none.
func (b *Browser) Title() string {
	if b.page != nil && b.page.Title != "" {
		return b.page.Title
	}
	return b.URL()
}

// History returns a copy of the session history and the current index.
func (b *Browser) History() ([]Entry, int) {
	return append([]Entry(nil), b.history...), b.hpos
}

// ScrollY is the vertical scroll offset in pixels.
func (b *Browser) ScrollY() float64 { return b.scrollY }

// Page is the current page (nil before the first load).
func (b *Browser) Page() *content.Page { return b.page }

// Navigate loads raw (a URL, a path, or a host name) as a new entry.
func (b *Browser) Navigate(raw string) {
	b.start(Entry{URL: raw}, loadNew)
}

// CanGoBack and CanGoForward report whether history has somewhere to go.
func (b *Browser) CanGoBack() bool    { return b.hpos > 0 }
func (b *Browser) CanGoForward() bool { return b.hpos >= 0 && b.hpos < len(b.history)-1 }

// Back goes one entry back in history.
func (b *Browser) Back() {
	if b.CanGoBack() {
		b.saveScroll()
		b.start(b.history[b.hpos-1], loadHistory)
	}
}

// Forward goes one entry forward in history.
func (b *Browser) Forward() {
	if b.CanGoForward() {
		b.saveScroll()
		b.start(b.history[b.hpos+1], loadHistory)
	}
}

// Reload loads the current entry again.
func (b *Browser) Reload() {
	if b.hpos >= 0 {
		b.saveScroll()
		b.start(b.history[b.hpos], loadReload)
	}
}

// Stop cancels the load in flight.
func (b *Browser) Stop() {
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	if b.loading {
		b.loading = false
		b.gen++ // ignore whatever the cancelled load sends
		b.dirty = true
	}
}

func (b *Browser) saveScroll() {
	if b.hpos >= 0 {
		b.history[b.hpos].ScrollY = b.scrollY
	}
}

func (b *Browser) start(e Entry, kind loadKind) {
	b.Stop()
	b.gen++
	gen := b.gen
	ctx, cancel := context.WithCancel(b.ctx)
	b.cancel = cancel
	b.loading = true
	b.pending, b.pendKnd = e, kind
	b.field.blur(e.URL)
	b.dirty = true
	width := float64(b.w)
	f := b.fetcher
	b.Go(func() {
		r := LoadResult{gen: gen, kind: kind, request: e.URL, width: width}
		r.page, r.err = content.Load(ctx, e.URL, f)
		if r.err != nil && ctx.Err() == nil {
			r.page, r.err = errorPage(ctx, e.URL, r.err, f)
		}
		if r.err == nil {
			r.box = r.page.Layout(width)
		}
		select {
		case b.loads <- r:
		case <-ctx.Done():
		}
	})
}

// Finish installs a finished load. Stale results (superseded or stopped
// loads) are dropped.
func (b *Browser) Finish(r LoadResult) {
	if r.gen != b.gen {
		return
	}
	b.loading = false
	b.cancel = nil
	b.dirty = true
	if r.err != nil {
		return // cancelled; keep the current page
	}
	b.page, b.box, b.boxW = r.page, r.box, r.width
	_, b.docH = b.box.Extent()
	entry := Entry{URL: r.page.URL}
	switch r.kind {
	case loadNew:
		if b.hpos >= 0 && b.history[b.hpos].URL == entry.URL {
			b.history[b.hpos] = entry // same URL again: don't stack it
		} else {
			b.history = append(b.history[:b.hpos+1], entry)
			b.hpos++
		}
		b.scrollY = 0
	case loadHistory:
		i := b.indexOf(b.pending)
		if i < 0 {
			i = b.hpos
		}
		b.hpos = i
		b.history[i].URL = entry.URL
		b.scrollY = b.history[i].ScrollY
	case loadReload:
		b.history[b.hpos].URL = entry.URL
		b.scrollY = b.history[b.hpos].ScrollY
	}
	b.scrollTo(b.scrollY)
	if u, err := url.Parse(entry.URL); err == nil && u.Fragment != "" && r.kind == loadNew {
		b.scrollToID(u.Fragment)
	}
	b.field.blur(b.URL())
}

func (b *Browser) indexOf(e Entry) int {
	for _, d := range []int{-1, 1} {
		i := b.hpos + d
		if i >= 0 && i < len(b.history) && b.history[i] == e {
			return i
		}
	}
	return -1
}

func errorPage(ctx context.Context, raw string, cause error, f *fetch.Fetcher) (*content.Page, error) {
	u := raw
	if abs, err := content.NormalizeURL(raw); err == nil {
		u = abs
	}
	title := "This page can’t be shown"
	var se *fetch.StatusError
	if errors.As(cause, &se) {
		title = fmt.Sprintf("HTTP %d", se.Status)
	}
	markup := fmt.Sprintf(`<!DOCTYPE html><html><head><title>%s</title>
<style>body{font-family:sans-serif;margin:48px;color:#202124;background:#fff}
h1{font-size:24px;font-weight:normal}p{color:#5f6368}code{font-family:monospace}</style></head>
<body><h1>%s</h1><p><code>%s</code></p><p>%s</p></body></html>`,
		html.EscapeString(title), html.EscapeString(title), html.EscapeString(u), html.EscapeString(cause.Error()))
	return content.LoadHTML(ctx, u, markup, f)
}

// Resize sets the window size in device pixels and lays the page out again
// if its CSS width changed.
func (b *Browser) Resize(dw, dh int) {
	if dw == b.dw && dh == b.dh {
		return
	}
	b.dw, b.dh = max(dw, 1), max(dh, 1)
	b.w = max(int(float64(b.dw)/b.scale), 1)
	b.h = max(int(float64(b.dh)/b.scale), ToolbarHeight+1)
	b.dirty = true
	if b.page != nil && float64(b.w) != b.boxW {
		b.box = b.page.Layout(float64(b.w))
		b.boxW = float64(b.w)
		_, b.docH = b.box.Extent()
	}
	b.scrollTo(b.scrollY)
}

func (b *Browser) viewH() float64 { return float64(b.h - ToolbarHeight) }

func (b *Browser) maxScroll() float64 { return math.Max(0, b.docH-b.viewH()) }

func (b *Browser) scrollTo(y float64) {
	y = math.Round(math.Min(math.Max(0, y), b.maxScroll()))
	if y != b.scrollY {
		b.scrollY = y
		b.dirty = true
	}
}

// Scroll moves the page by dy pixels (positive is down).
func (b *Browser) Scroll(dy float64) { b.scrollTo(b.scrollY + dy) }

// Wheel scrolls by mouse wheel notches (positive is down).
func (b *Browser) Wheel(notches int) { b.Scroll(float64(notches * wheelStep)) }

func (b *Browser) scrollToID(id string) bool {
	if bx := b.box.ByID(id); bx != nil {
		b.scrollTo(bx.Y)
		return true
	}
	return false
}

// Click handles a primary-button click at device pixel (dx, dy).
func (b *Browser) Click(dx, dy int) {
	x, y := b.css(dx, dy)
	if y < ToolbarHeight {
		b.clickToolbar(x, y)
		return
	}
	if b.field.focused {
		b.field.blur(b.URL())
		b.dirty = true
	}
	if b.box == nil {
		return
	}
	n := b.box.HitTest(float64(x), float64(y-ToolbarHeight)+b.scrollY)
	if a := closestLink(n); a != nil {
		b.follow(a.Get("href"))
	}
}

// LinkAt returns the absolute URL of the link under device pixel (dx, dy), or "".
func (b *Browser) LinkAt(dx, dy int) string {
	x, y := b.css(dx, dy)
	if y < ToolbarHeight || b.box == nil {
		return ""
	}
	a := closestLink(b.box.HitTest(float64(x), float64(y-ToolbarHeight)+b.scrollY))
	if a == nil {
		return ""
	}
	u, err := b.page.Resolve(a.Get("href"))
	if err != nil {
		return ""
	}
	return u
}

func closestLink(n *dom.Node) *dom.Node {
	for ; n != nil; n = n.Parent {
		if n.Type == dom.TypeElement && (n.Tag == "a" || n.Tag == "area") && strings.TrimSpace(n.Get("href")) != "" {
			return n
		}
	}
	return nil
}

func (b *Browser) follow(href string) {
	href = strings.TrimSpace(href)
	if strings.HasPrefix(strings.ToLower(href), "javascript:") {
		return
	}
	abs, err := b.page.Resolve(href)
	if err != nil {
		return
	}
	cur, err1 := url.Parse(b.URL())
	next, err2 := url.Parse(abs)
	if err1 == nil && err2 == nil && next.Fragment != "" {
		c, n := *cur, *next
		c.Fragment, n.Fragment = "", ""
		if c == n { // same document: scroll, and add an entry like a browser does
			b.saveScroll()
			b.history = append(b.history[:b.hpos+1], Entry{URL: abs})
			b.hpos++
			if !b.scrollToID(next.Fragment) {
				b.scrollTo(0)
			}
			b.field.blur(abs)
			b.dirty = true
			return
		}
	}
	b.Navigate(abs)
}

func (b *Browser) css(dx, dy int) (int, int) {
	return int(float64(dx) / b.scale), int(float64(dy) / b.scale)
}

// Frame draws the window in device pixels: toolbar, then the visible part
// of the page.
func (b *Browser) Frame() *image.NRGBA {
	b.dirty = false
	dst := image.NewNRGBA(image.Rect(0, 0, b.dw, b.dh))
	b.drawToolbar(dst)
	top := int(math.Round(ToolbarHeight * b.scale))
	sy := int(math.Round(b.scrollY * b.scale))
	view := image.NewNRGBA(image.Rect(0, sy, b.dw, sy+max(b.dh-top, 0)))
	if b.box != nil {
		paint.PaintScaled(view, b.box, b.scale)
	} else {
		skia.Fill(view, view.Bounds(), white)
	}
	for y := 0; y < view.Rect.Dy(); y++ {
		copy(dst.Pix[dst.PixOffset(0, top+y):dst.PixOffset(b.dw, top+y)],
			view.Pix[y*view.Stride:y*view.Stride+b.dw*4])
	}
	return dst
}
