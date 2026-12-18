// Command chromiumgo-uictl is a reference Go UI controller (mirroring
// godeep/tools/uictl) that spawns chromiumgo-engine over an inherited AF_UNIX
// socketpair, drives tabs and the omnibox over UILink, and optionally saves a
// viewport screenshot.
//
//	go run ./cmd/chromiumgo-uictl --engine ./bin/chromiumgo-engine --url https://example.com --shot out.png
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/ipc/host"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
)

func main() {
	enginePath := flag.String("engine", "", "path to chromiumgo-engine binary (required)")
	urlStr := flag.String("url", "", "URL or omnibox query to open")
	suggest := flag.String("suggest", "", "query omnibox suggestions and print them")
	shot := flag.String("shot", "", "save rendered viewport PNG to this path")
	profile := flag.String("profile", "", "optional profile dir passed to engine")
	flag.Parse()

	if *enginePath == "" {
		fmt.Fprintln(os.Stderr, "usage: chromiumgo-uictl --engine PATH [--url URL] [--suggest QUERY] [--shot out.png]")
		os.Exit(2)
	}

	uiEnd, engEnd, err := uilink.Socketpair()
	if err != nil {
		fail(err)
	}

	args := []string{"--ui-fd", "3"}
	if *profile != "" {
		args = append(args, "--profile", *profile)
	}
	if *urlStr != "" {
		args = append(args, "--url", *urlStr)
	}
	cmd := exec.Command(*enginePath, args...)
	cmd.ExtraFiles = []*os.File{engEnd} // inherited as fd 3
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		_ = uiEnd.Close()
		_ = engEnd.Close()
		fail(err)
	}
	_ = engEnd.Close() // Rule 2: only the child holds its end of the socketpair

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stateCh := make(chan browser.StateSnapshot, 16)
	frameCh := make(chan host.FrameNotice, 16)
	cli := uilink.NewClient(uiEnd)
	cli.OnNotice = func(method string, params json.RawMessage) {
		switch method {
		case host.NoticeState:
			var st browser.StateSnapshot
			if json.Unmarshal(params, &st) == nil {
				select {
				case stateCh <- st:
				default:
				}
			}
		case host.NoticeFrame:
			var fr host.FrameNotice
			if json.Unmarshal(params, &fr) == nil {
				select {
				case frameCh <- fr:
				default:
				}
			}
		}
	}

	h, err := cli.Hello(ctx, "chromiumgo-uictl", "0.2")
	if err != nil {
		fail(err)
	}
	fmt.Printf("connected: engine=%s version=%s proto=%d\n", h.Name, h.Version, h.Proto)

	// Wait for initial load to finish.
	var lastState browser.StateSnapshot
	deadline := time.After(10 * time.Second)
waitLoad:
	for {
		select {
		case st := <-stateCh:
			lastState = st
			if len(st.Tabs) > 0 && !st.Tabs[0].Loading {
				break waitLoad
			}
		case <-deadline:
			break waitLoad
		}
	}
	if len(lastState.Tabs) > 0 {
		t := lastState.Tabs[0]
		fmt.Printf("active tab #%d: %q (%s)\n", t.ID, t.Title, t.URL)
	}

	if *suggest != "" {
		var sr host.SuggestResult
		if err := cli.Call(ctx, host.MethodOmniboxSuggest, host.SuggestParams{Query: *suggest}, &sr, nil); err != nil {
			fail(err)
		}
		fmt.Printf("omnibox suggestions for %q (%d):\n", *suggest, len(sr.Suggestions))
		for _, sg := range sr.Suggestions {
			fmt.Printf("  [%s] %s -> %s\n", sg.Kind, sg.Title, sg.URL)
		}
	}

	if *shot != "" {
		var sr host.SnapshotResult
		if err := cli.Call(ctx, host.MethodFrameSnapshot, host.SnapshotParams{Path: *shot}, &sr, nil); err != nil {
			fail(err)
		}
		fmt.Printf("wrote %s (%dx%d)\n", sr.Path, sr.Width, sr.Height)
	}

	// Rule 1: closing UI end sends EOF, shutting down the engine cleanly.
	_ = cli.Close()
	if err := cmd.Wait(); err != nil {
		fail(fmt.Errorf("engine exit: %w", err))
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "chromiumgo-uictl: %v\n", err)
	os.Exit(1)
}
