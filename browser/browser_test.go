package browser

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/layout"
)

// site writes two linked pages to a temporary directory and returns the
// file URL of each.
func site(t *testing.T) (one, two string) {
	t.Helper()
	dir := t.TempDir()
	var paras strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&paras, "<p>Paragraph %d</p>\n", i)
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
	}
	one = write("one.html", `<title>One</title><body style="margin:0"><p style="margin:0"><a href="two.html">two</a> <a href="two.html#end">end</a></p></body>`)
	two = write("two.html", `<title>Two</title><body style="margin:0"><h1 id="top" style="margin:0">Two</h1>`+paras.String()+`<h2 id="end">End</h2><p><a href="#top">top</a></p></body>`)
	return one, two
}

func newBrowser(t *testing.T, scale float64) *Browser {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return New(ctx, nil, int(800*scale), int(600*scale), scale)
}

// settle waits for the load in flight and installs it.
func settle(t *testing.T, b *Browser) {
	t.Helper()
	select {
	case r := <-b.Loads():
		b.Finish(r)
	case <-time.After(10 * time.Second):
		t.Fatal("load did not finish")
	}
	if b.Loading() {
		t.Fatal("still loading after Finish")
	}
}

// clickText clicks the middle of the first run whose text is s, in device pixels.
func clickText(t *testing.T, b *Browser, s string) {
	t.Helper()
	for _, bx := range flatten(b.box) {
		for _, ln := range bx.Lines {
			for _, r := range ln.Runs {
				if r.Text == s {
					x := (r.X + r.W/2) * b.scale
					y := (ln.Y + ln.H/2 - b.scrollY + ToolbarHeight) * b.scale
					b.Click(int(x), int(y))
					return
				}
			}
		}
	}
	t.Fatalf("no run %q on the page", s)
}

func TestHistoryLinksAndFragments(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		t.Run(fmt.Sprint("scale", scale), func(t *testing.T) {
			one, two := site(t)
			b := newBrowser(t, scale)
			b.Navigate(one)
			settle(t, b)
			if b.URL() != one || b.Title() != "One" {
				t.Fatalf("url %q title %q", b.URL(), b.Title())
			}
			if b.CanGoBack() || b.CanGoForward() {
				t.Fatal("fresh history can move")
			}

			clickText(t, b, "end")
			if !b.Loading() {
				t.Fatal("link click did not start a load")
			}
			settle(t, b)
			if b.URL() != two+"#end" {
				t.Fatalf("after click url %q", b.URL())
			}
			if b.ScrollY() == 0 || b.ScrollY() != b.maxScroll() {
				t.Fatalf("#end scroll %v, max %v", b.ScrollY(), b.maxScroll())
			}

			clickText(t, b, "top") // same document: no load
			if b.Loading() || b.ScrollY() != 0 || b.URL() != two+"#top" {
				t.Fatalf("#top: loading %v scroll %v url %q", b.Loading(), b.ScrollY(), b.URL())
			}
			b.Wheel(3)
			if b.ScrollY() != 3*wheelStep {
				t.Fatalf("wheel scroll %v", b.ScrollY())
			}

			b.Back() // to two#end, with its scroll
			settle(t, b)
			if b.URL() != two+"#end" || b.ScrollY() != b.maxScroll() {
				t.Fatalf("back: url %q scroll %v", b.URL(), b.ScrollY())
			}
			b.KeyPress(Key{Name: "Left", Alt: true})
			settle(t, b)
			if b.URL() != one || !b.CanGoForward() || b.CanGoBack() {
				t.Fatalf("back to one: url %q", b.URL())
			}
			b.Forward()
			settle(t, b)
			if b.URL() != two+"#end" {
				t.Fatalf("forward: url %q", b.URL())
			}
			h, i := b.History()
			if len(h) != 3 || i != 1 {
				t.Fatalf("history %v at %d", h, i)
			}

			b.Navigate(one) // a new entry drops the forward list
			settle(t, b)
			h, i = b.History()
			if len(h) != 3 || i != 2 || h[2].URL != one {
				t.Fatalf("history after navigate %v at %d", h, i)
			}
		})
	}
}

func TestURLFieldEditing(t *testing.T) {
	one, _ := site(t)
	b := newBrowser(t, 1)
	b.KeyPress(Key{Rune: 'l', Ctrl: true})
	if _, focused := b.FieldText(); !focused {
		t.Fatal("Ctrl+L did not focus the field")
	}
	for _, r := range "xyz" {
		b.KeyPress(Key{Rune: r})
	}
	b.KeyPress(Key{Name: "Backspace"})
	b.KeyPress(Key{Name: "Home"})
	b.KeyPress(Key{Rune: 'a'})
	if s, _ := b.FieldText(); s != "axy" {
		t.Fatalf("field %q, want axy", s)
	}
	b.KeyPress(Key{Rune: 'a', Ctrl: true}) // select all, then typing replaces
	b.Paste(" " + one + "\n")
	if s, _ := b.FieldText(); s != one {
		t.Fatalf("field %q after paste", s)
	}
	b.KeyPress(Key{Name: "Enter"})
	settle(t, b)
	if s, focused := b.FieldText(); focused || s != one || b.URL() != one {
		t.Fatalf("after Enter field %q focused %v url %q", s, focused, b.URL())
	}
	b.FocusURL()
	b.KeyPress(Key{Rune: 'q'})
	b.KeyPress(Key{Name: "Escape"}) // restores the page URL
	if s, focused := b.FieldText(); focused || s != one {
		t.Fatalf("after Escape field %q focused %v", s, focused)
	}
}

func TestErrorPageAndStop(t *testing.T) {
	b := newBrowser(t, 1)
	missing := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(t.TempDir(), "missing.html"))}).String()
	b.Navigate(missing)
	settle(t, b)
	if b.Title() != "This page can’t be shown" || b.URL() != missing {
		t.Fatalf("error page: title %q url %q", b.Title(), b.URL())
	}

	one, _ := site(t)
	b.Navigate(one)
	b.Stop()
	select {
	case r := <-b.Loads():
		b.Finish(r) // a stopped load's result must be ignored
	case <-time.After(200 * time.Millisecond):
	}
	if b.URL() != missing || b.Loading() {
		t.Fatalf("after Stop: url %q loading %v", b.URL(), b.Loading())
	}
}

func TestFrameAndResize(t *testing.T) {
	_, two := site(t)
	b := newBrowser(t, 2)
	b.Navigate(two)
	settle(t, b)
	f := b.Frame()
	if f.Bounds().Dx() != 1600 || f.Bounds().Dy() != 1200 || b.Dirty() {
		t.Fatalf("frame %v dirty %v", f.Bounds(), b.Dirty())
	}
	b.KeyPress(Key{Name: "End"})
	end := b.ScrollY()
	b.Resize(1600, 2400) // taller: less to scroll
	if b.ScrollY() >= end || b.ScrollY() != b.maxScroll() {
		t.Fatalf("scroll %v after resize, was %v, max %v", b.ScrollY(), end, b.maxScroll())
	}
	if !b.Dirty() {
		t.Fatal("resize did not mark the frame dirty")
	}
}

func flatten(b *layout.Box) []*layout.Box {
	if b == nil {
		return nil
	}
	out := []*layout.Box{b}
	for _, c := range b.Children {
		out = append(out, flatten(c)...)
	}
	return out
}
