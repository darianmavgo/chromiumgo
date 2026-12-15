// Package content loads a page and turns it into pixels: fetch, DOM, CSS,
// WebAssembly canvases, layout, and paint. It is the milestone's content/
// layer (Chromium's content embedding without a browser UI).
package content

import (
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/skia"
	"github.com/darianmavgo/chromiumgo/v8/wasm"
)

// DefaultViewport is the layout width when none is configured.
const DefaultViewport = 800

// Options controls one render.
type Options struct {
	ViewportWidth float64
	Fetcher       *fetch.Fetcher
}

// Result is a rasterized page.
type Result struct {
	Image    *image.NRGBA
	URL      string
	Warnings []string
}

// Render loads raw (an http(s) URL, a file URL, or a filesystem path) and
// returns a PNG-ready image.
func Render(ctx context.Context, raw string, opt Options) (*Result, error) {
	abs, err := NormalizeURL(raw)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(abs)
	if err != nil {
		return nil, err
	}
	f := opt.Fetcher
	if f == nil {
		f = fetch.New()
	}
	width := opt.ViewportWidth
	if width <= 0 {
		width = DefaultViewport
	}

	res, err := f.Get(ctx, abs)
	if err != nil {
		return nil, err
	}
	doc, err := dom.ParseString(string(res.Body))
	if err != nil {
		return nil, fmt.Errorf("content: parse: %w", err)
	}
	base := u
	if b := doc.First("base"); b != nil {
		if href := strings.TrimSpace(b.Get("href")); href != "" {
			if bu, err := url.Parse(href); err == nil {
				base = u.ResolveReference(bu)
			}
		}
	}

	out := &Result{URL: abs}
	var sheets []string
	replaced := map[*dom.Node]image.Image{}
	var wasmErr error

	var walk func(*dom.Node)
	walk = func(n *dom.Node) {
		if n == nil {
			return
		}
		switch n.Tag {
		case "style":
			sheets = append(sheets, n.TextContent())
		case "link":
			if hasWord(n.Get("rel"), "stylesheet") && n.Get("href") != "" {
				b, err := readRef(ctx, base, n.Get("href"), f)
				if err != nil {
					out.Warnings = append(out.Warnings, err.Error())
				} else {
					sheets = append(sheets, string(b))
				}
			}
		case "img":
			if src := n.Get("src"); src != "" {
				b, err := readRef(ctx, base, src, f)
				if err != nil {
					out.Warnings = append(out.Warnings, err.Error())
					break
				}
				img, _, err := skia.Decode(b)
				if err != nil {
					out.Warnings = append(out.Warnings, fmt.Sprintf("image %s: %v", src, err))
					break
				}
				replaced[n] = img
			}
		case "script":
			if wasmErr != nil || !strings.EqualFold(n.Get("type"), "application/wasm") {
				break
			}
			if err := runWasm(ctx, doc, n, base, f, replaced); err != nil {
				wasmErr = err
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(doc)
	if wasmErr != nil {
		return nil, wasmErr
	}

	order := 0
	rules := css.Parse(css.UserAgent, css.OriginUA, &order)
	for _, sheet := range sheets {
		rules = append(rules, css.Parse(sheet, css.OriginAuthor, &order)...)
	}
	styles := css.Apply(doc, rules)
	box := layout.Layout(doc, styles, replaced, skia.NewFonts(), width)
	out.Image = paint.Paint(box, width)
	return out, nil
}

func runWasm(ctx context.Context, doc, script *dom.Node, base *url.URL, f *fetch.Fetcher, replaced map[*dom.Node]image.Image) error {
	src := strings.TrimSpace(script.Get("src"))
	if src == "" {
		return fmt.Errorf("wasm: script has no src")
	}
	b, err := readRef(ctx, base, src, f)
	if err != nil {
		return fmt.Errorf("wasm: %w", err)
	}
	id := script.Get("data-canvas")
	var canvas *dom.Node
	if id != "" {
		canvas = doc.ByID(id)
	}
	if canvas == nil {
		canvas = doc.First("canvas")
	}
	if canvas == nil {
		return fmt.Errorf("wasm: no canvas for %s", src)
	}
	w, h := canvasPixels(canvas)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if err := wasm.Run(ctx, b, img); err != nil {
		return err
	}
	replaced[canvas] = img
	return nil
}

func canvasPixels(n *dom.Node) (int, int) {
	w, h := 300, 150
	if v, err := strconv.Atoi(strings.TrimSpace(n.Get("width"))); err == nil && v > 0 {
		w = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(n.Get("height"))); err == nil && v > 0 {
		h = v
	}
	return w, h
}

func readRef(ctx context.Context, base *url.URL, ref string, f *fetch.Fetcher) ([]byte, error) {
	if strings.HasPrefix(ref, "data:") {
		return decodeData(ref)
	}
	u, err := url.Parse(ref)
	if err != nil {
		return nil, err
	}
	abs := base.ResolveReference(u)
	if abs.Scheme == "file" && (base.Scheme == "http" || base.Scheme == "https") {
		return nil, fmt.Errorf("blocked file URL from %s", base.Scheme)
	}
	res, err := f.Get(ctx, abs.String())
	if err != nil {
		if res != nil && len(res.Body) > 0 {
			return nil, err
		}
		return nil, err
	}
	return res.Body, nil
}

func decodeData(s string) ([]byte, error) {
	rest := strings.TrimPrefix(s, "data:")
	comma := strings.Index(rest, ",")
	if comma < 0 {
		return nil, fmt.Errorf("bad data url")
	}
	meta, data := rest[:comma], rest[comma+1:]
	if strings.Contains(strings.ToLower(meta), ";base64") {
		return base64.StdEncoding.DecodeString(data)
	}
	un, err := url.PathUnescape(data)
	if err != nil {
		return nil, err
	}
	return []byte(un), nil
}

func hasWord(s, word string) bool {
	for _, p := range strings.Fields(s) {
		if strings.EqualFold(p, word) {
			return true
		}
	}
	return false
}

// NormalizeURL accepts an absolute URL or a filesystem path.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("empty url")
	}
	if strings.Contains(raw, "://") {
		return raw, nil
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
		return u.String(), nil
	}
	if !strings.ContainsAny(raw, "/\\") && strings.Contains(raw, ".") {
		return "https://" + raw, nil
	}
	return "", fmt.Errorf("not a url or file: %s", raw)
}
