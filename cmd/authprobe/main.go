// Command authprobe probes a live sign-in page (default: https://accounts.google.com)
// to report HTTP redirects, persistent cookies received, scripts executed,
// form inputs/buttons discovered, and any JS errors.
//
//	CGO_ENABLED=0 go run ./cmd/authprobe [url]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
)

func main() {
	settle := flag.Duration("settle", 500*time.Millisecond, "virtual clock settle duration")
	width := flag.Float64("width", 1280, "viewport width")
	flag.Parse()

	target := "https://accounts.google.com"
	if flag.NArg() > 0 {
		target = flag.Arg(0)
	}

	tmpDir, err := os.MkdirTemp("", "chromiumgo-authprobe-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "authprobe: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	st, err := store.Open(filepath.Join(tmpDir, "chromiumgo.db"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "authprobe store: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	jar, err := fetch.OpenCookieJar(st.DB())
	if err != nil {
		fmt.Fprintf(os.Stderr, "authprobe jar: %v\n", err)
		os.Exit(1)
	}

	f := fetch.New()
	f.SetCookieJar(jar)
	f.UserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	t0 := time.Now()
	page, err := content.LoadWithOptions(ctx, target, content.Options{
		ViewportWidth:  *width,
		ViewportHeight: 800,
		Fetcher:        f,
		Store:          st,
		Settle:         *settle,
	})
	elapsed := time.Since(t0)
	if err != nil {
		fmt.Fprintf(os.Stderr, "authprobe load failed (%v): %v\n", elapsed.Round(time.Millisecond), err)
		os.Exit(1)
	}
	defer page.Close()

	box := page.Layout(*width)
	w, h := box.Extent()

	var inputs []string
	var buttons []string
	var iframes int
	page.Doc.Walk(func(n *dom.Node) {
		if n.Type != dom.TypeElement {
			return
		}
		switch n.Tag {
		case "input":
			tp := n.Get("type")
			if tp == "" {
				tp = "text"
			}
			if !strings.EqualFold(tp, "hidden") {
				inputs = append(inputs, fmt.Sprintf("<input type=%q name=%q id=%q placeholder=%q aria-label=%q>",
					tp, n.Get("name"), n.Get("id"), n.Get("placeholder"), n.Get("aria-label")))
			}
		case "button":
			txt := strings.Join(strings.Fields(n.TextContent()), " ")
			if txt != "" {
				buttons = append(buttons, txt)
			}
		case "iframe":
			iframes++
		}
	})

	fmt.Printf("Target:      %s\n", target)
	fmt.Printf("Final URL:   %s\n", page.URL)
	fmt.Printf("Title:       %q\n", page.Title)
	fmt.Printf("Elapsed:     %v\n", elapsed.Round(time.Millisecond))
	fmt.Printf("Layout:      %.0fx%.0f\n", w, h)
	fmt.Printf("Cookies:     %d stored (%d bytes visible to document.cookie)\n", jar.Count(), len(jar.DocumentCookie(page.Base)))
	fmt.Printf("Scripts run: %d\n", page.ScriptsRun)
	fmt.Printf("Iframes:     %d\n", iframes)
	fmt.Printf("Warnings:    %d\n", len(page.Warnings))
	fmt.Printf("JS errors:   %d\n", len(page.JSErrors))
	for i, je := range page.JSErrors {
		if i >= 5 {
			break
		}
		fmt.Printf("  js err[%d]: %v\n", i, je)
	}
	fmt.Printf("Visible inputs (%d):\n", len(inputs))
	for _, in := range inputs {
		fmt.Printf("  %s\n", in)
	}
	fmt.Printf("Buttons (%d): %v\n", len(buttons), buttons)
}
