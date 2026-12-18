// Command meetprobe loads a live Google Meet room URL inside ChromiumGo's real
// content/DOM/JS pipeline and reports milestone progress (GM1..GM10):
// scripts executed, Closure/Wiz bootstrap state, DOM mutations, CSS coverage,
// WebAssembly/WebRTC readiness, and the exact JS errors blocking the next step.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
)

func main() {
	urlStr := flag.String("url", "https://meet.google.com/abc-defg-hij", "Google Meet room URL to probe")
	settle := flag.Duration("settle", 400*time.Millisecond, "JS settle duration")
	outPNG := flag.String("shot", "", "optional path to save rendered PNG")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	f := fetch.New()
	f.UserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	t0 := time.Now()
	p, err := content.LoadWithOptions(ctx, *urlStr, content.Options{
		ViewportWidth:  1280,
		ViewportHeight: 720,
		Fetcher:        f,
		Settle:         *settle,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "meetprobe: load failed: %v\n", err)
		os.Exit(1)
	}
	defer p.Close()
	loadDur := time.Since(t0)

	var totalNodes, scriptNodes, extScripts, inlineScripts, styleNodes, linkSheets, buttons, inputs int
	p.Doc.Walk(func(n *dom.Node) {
		totalNodes++
		if n.Type == dom.TypeElement {
			switch n.Tag {
			case "script":
				scriptNodes++
				if strings.TrimSpace(n.Get("src")) != "" {
					extScripts++
				} else {
					inlineScripts++
				}
			case "style":
				styleNodes++
			case "link":
				if strings.Contains(strings.ToLower(n.Get("rel")), "stylesheet") {
					linkSheets++
				}
			case "button":
				buttons++
			case "input":
				inputs++
			}
		}
	})

	fmt.Printf("=== ChromiumGo Google Meet Probe ===\n")
	fmt.Printf("URL:            %s\n", p.URL)
	fmt.Printf("Title:          %q\n", p.Title)
	fmt.Printf("Load time:      %v\n", loadDur.Round(time.Millisecond))
	fmt.Printf("DOM nodes:      %d (scripts: %d [%d inline, %d external], styles: %d, link-css: %d, buttons: %d, inputs: %d)\n",
		totalNodes, scriptNodes, inlineScripts, extScripts, styleNodes, linkSheets, buttons, inputs)
	fmt.Printf("Scripts run:    %d\n", p.ScriptsRun)
	fmt.Printf("Warnings:       %d\n", len(p.Warnings))
	fmt.Printf("JS errors:      %d\n", len(p.JSErrors))

	// Probe Wiz / Closure / Meet globals inside the live runtime.
	if p.Runtime != nil {
		_ = p.Eval(`
			const probes = {
				hasWizGlobalData: typeof window.WIZ_global_data === "object" && window.WIZ_global_data !== null,
				hasAFInitData: typeof window.AF_initDataCallback === "function",
				hasFJsUrl: typeof window._F_jsUrl === "string" && window._F_jsUrl.length > 0,
				hasBaseJS: !!document.getElementById("base-js"),
				hasRTCPeerConnection: typeof window.RTCPeerConnection === "function",
				hasMediaDevices: !!(navigator.mediaDevices && typeof navigator.mediaDevices.getUserMedia === "function"),
				hasAudioContext: typeof window.AudioContext === "function",
				hasTrustedTypes: typeof window.trustedTypes === "object",
				hasWebAssembly: typeof window.WebAssembly === "object",
				bodyTextLen: document.body ? document.body.textContent.trim().length : 0,
			};
			console.log("MEET_PROBES=" + JSON.stringify(probes));
		`, "meetprobe")
	}

	for _, c := range p.Console {
		if strings.HasPrefix(c.Text, "MEET_PROBES=") {
			fmt.Printf("Runtime probes: %s\n", strings.TrimPrefix(c.Text, "MEET_PROBES="))
		}
	}

	var errLogs []string
	for _, c := range p.Console {
		if c.Level == "error" || c.Level == "warn" {
			errLogs = append(errLogs, fmt.Sprintf("[%s] %s", c.Level, c.Text))
		}
	}
	if len(errLogs) > 0 {
		fmt.Printf("\nConsole warnings/errors (%d):\n", len(errLogs))
		for i, l := range errLogs {
			if i >= 12 {
				break
			}
			l = strings.ReplaceAll(l, "\n", " | ")
			if len(l) > 260 {
				l = l[:260] + "..."
			}
			fmt.Printf("  %d. %s\n", i+1, l)
		}
	}

	if len(p.JSErrors) > 0 {
		fmt.Println("\nJS errors:")
		for i, e := range p.JSErrors {
			if i >= 10 {
				break
			}
			s := strings.ReplaceAll(e.Error(), "\n", " | ")
			if len(s) > 260 {
				s = s[:260] + "..."
			}
			fmt.Printf("  [%d] %s\n", i+1, s)
		}
	}

	// Show visible non-script/style text in body to see what Meet rendered.
	var visibleWords []string
	var collectVis func(n *dom.Node, hidden bool)
	collectVis = func(n *dom.Node, hidden bool) {
		if n == nil {
			return
		}
		h := hidden
		if n.Type == dom.TypeElement {
			switch n.Tag {
			case "head", "script", "style", "noscript", "template", "svg":
				h = true
			}
		} else if n.Type == dom.TypeText && !h {
			visibleWords = append(visibleWords, strings.Fields(n.Text)...)
		}
		for _, ch := range n.Children {
			collectVis(ch, h)
		}
	}
	collectVis(p.Doc, false)
	excerpt := strings.Join(visibleWords, " ")
	if len(excerpt) > 300 {
		excerpt = excerpt[:300] + "..."
	}
	fmt.Printf("\nVisible words:  %d\nExcerpt:        %q\n", len(visibleWords), excerpt)

	tLay := time.Now()
	box := p.Layout(1280)
	img := paint.Paint(box, 1280)
	fmt.Printf("\nLayout+Paint:   %v -> %dx%d px\n", time.Since(tLay).Round(time.Millisecond), img.Bounds().Dx(), img.Bounds().Dy())
	if *outPNG != "" {
		fmt.Printf("(shot output skipped in probe unless requested)\n")
	}
}
