// Command chromiumgo-shell is the interactive browser: a toolbar, a page
// view, scrolling, links and history, in an X11 window (XWayland on
// Wayland desktops).
//
//	chromiumgo-shell [url-or-path] [--profile dir] [--size 1280x800] [--scale 2]
//	                 [--shot out.png]
//
// --shot loads the page, writes the window's frame to a PNG and exits
// without opening a window.
package main

import (
	"context"
	"flag"
	"fmt"
	"image/png"
	"os"
	"os/signal"
	"strings"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/profiles"
	"github.com/darianmavgo/chromiumgo/ui/x11"
)

func main() {
	prof := flag.String("profile", "", "profile directory (default $CHROMIUMGO_PROFILE or ~/.chromiumgo)")
	size := flag.String("size", "1280x800", "window size in CSS pixels")
	scale := flag.Float64("scale", 0, "device pixels per CSS pixel (default $CHROMIUMGO_SCALE, $GDK_SCALE, the profile's device_scale, or 1)")
	userAgent := flag.String("user-agent", "", "User-Agent preset name or custom string (overrides profile and $CHROMIUMGO_USER_AGENT)")
	shot := flag.String("shot", "", "write one frame to this PNG and exit, without a window")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	p, err := profiles.Open(ctx, profiles.Dir(*prof))
	if err != nil {
		fail(err)
	}
	defer p.Close()
	if strings.TrimSpace(*userAgent) != "" {
		p.Fetcher.SetUserAgent(*userAgent)
	}

	var w, h int
	if _, err := fmt.Sscanf(*size, "%dx%d", &w, &h); err != nil || w < 100 || h < 100 {
		fail(fmt.Errorf("bad --size %q", *size))
	}
	s := *scale
	if s <= 0 {
		s = x11.DisplayScale()
		if v, ok := p.Float(ctx, "device_scale"); ok && v > 0 && os.Getenv("CHROMIUMGO_SCALE") == "" {
			s = v
		}
	}
	start := strings.Join(flag.Args(), " ")
	if start == "" {
		start, _, _ = p.Store.Get(ctx, "homepage")
	}

	b := browser.New(ctx, p.Fetcher, int(float64(w)*s), int(float64(h)*s), s)
	if *shot != "" {
		if start == "" {
			fail(fmt.Errorf("--shot needs a URL"))
		}
		b.Navigate(start)
		b.Finish(<-b.Loads())
		if err := writePNG(*shot, b); err != nil {
			fail(err)
		}
		return
	}

	win, err := x11.Open("ChromiumGo", int(float64(w)*s), int(float64(h)*s))
	if err != nil {
		fail(err)
	}
	defer win.Close()
	if start != "" {
		b.Navigate(start)
	} else {
		b.FocusURL()
	}
	title := ""
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-b.Loads():
			b.Finish(r)
		case ev := <-win.Events():
			if !handle(b, ev) {
				return
			}
		}
		// Take everything already queued before drawing, so a burst of
		// wheel events or a resize drag draws once.
	drain:
		for {
			select {
			case ev := <-win.Events():
				if !handle(b, ev) {
					return
				}
			case r := <-b.Loads():
				b.Finish(r)
			default:
				break drain
			}
		}
		if b.Dirty() {
			win.Show(b.Frame())
		}
		if t := b.Title(); t != title {
			title = t
			win.SetTitle(strings.TrimSpace(t + " — ChromiumGo"))
		}
	}
}

// handle applies one window event. It returns false when the window closed.
func handle(b *browser.Browser, ev x11.Event) bool {
	switch e := ev.(type) {
	case x11.Closed:
		return false
	case x11.Resize:
		b.Resize(e.W, e.H)
	case x11.Expose:
		b.Invalidate()
	case x11.KeyPress:
		b.KeyPress(e.Key)
	case x11.Button:
		switch e.Button {
		case 1:
			b.Click(e.X, e.Y)
		case 4:
			b.Wheel(-1)
		case 5:
			b.Wheel(1)
		case 8:
			b.Back()
		case 9:
			b.Forward()
		}
	}
	return true
}

func writePNG(path string, b *browser.Browser) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, b.Frame()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "chromiumgo-shell: %v\n", err)
	os.Exit(1)
}
