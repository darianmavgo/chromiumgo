// Command chromiumgo-engine is the pure-Go (CGO_ENABLED=0) browser engine
// process spawned by the native macOS Darwin UI (ChromiumGo.app) over an
// inherited AF_UNIX socketpair (GoDeep UILink paradigm).
//
//	chromiumgo-engine --ui-fd 3 [--profile dir] [--url URL] [--width 1200] [--height 760] [--scale 2]
//
// The UI owns this process's lifetime: closing the socketpair sends EOF and
// shuts chromiumgo-engine down cleanly.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/darianmavgo/chromiumgo/ipc/host"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/profiles"
)

func main() {
	uiFD := flag.Int("ui-fd", -1, "inherited AF_UNIX socketpair file descriptor (or $CHROMIUMGO_UI_FD)")
	profDir := flag.String("profile", "", "profile directory (default $CHROMIUMGO_PROFILE or ~/.chromiumgo)")
	initURL := flag.String("url", "", "initial URL to open in tab 1 (defaults to chromiumgo://newtab)")
	width := flag.Int("width", 1200, "initial viewport width in CSS pixels")
	height := flag.Int("height", 760, "initial viewport height in CSS pixels")
	scale := flag.Float64("scale", 2.0, "initial backing scale factor (2.0 for Retina)")
	userAgent := flag.String("user-agent", "", "User-Agent preset name or custom string (overrides profile and $CHROMIUMGO_USER_AGENT)")
	devtoolsSock := flag.String("devtools-sock", "", "AF_UNIX socket path for live DevTools attachment (default <profile>/devtools.sock, \"none\" to disable)")
	flag.Parse()

	var rw io.ReadWriteCloser
	var err error
	if *uiFD >= 0 {
		rw, err = uilink.OpenFD(*uiFD)
	} else {
		rw, err = uilink.OpenEnv()
	}
	if err != nil {
		fail(err)
	}
	if rw == nil {
		fail(fmt.Errorf("no UI link provided: pass --ui-fd N or set %s=N (inherited AF_UNIX socketpair)", uilink.EnvFD))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dir := profiles.Dir(*profDir)
	prof, err := profiles.Open(ctx, dir)
	if err != nil {
		_ = rw.Close()
		fail(err)
	}
	defer prof.Close()

	if strings.TrimSpace(*userAgent) != "" {
		prof.Fetcher.SetUserAgent(*userAgent)
	} else if ua := prof.Fetcher.GetUserAgent(); ua == "" || ua == fetch.DefaultUserAgent {
		// Use a standard Mozilla/5.0 User-Agent that honestly identifies ChromiumGo.
		prof.Fetcher.SetUserAgent(fetch.ChromiumGoUserAgent)
	}

	sockPath := *devtoolsSock
	if sockPath == "" {
		sockPath = filepath.Join(dir, "devtools.sock")
	} else if sockPath == "none" {
		sockPath = ""
	}

	svc, err := host.NewService(ctx, host.Options{
		Fetcher:        prof.Fetcher,
		Store:          prof.Store,
		InitialURL:     *initURL,
		Width:          *width,
		Height:         *height,
		Scale:          *scale,
		DevToolsSocket: sockPath,
	})
	if err != nil {
		_ = rw.Close()
		fail(err)
	}

	if err := svc.Serve(ctx, rw); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, context.Canceled) {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "chromiumgo-engine: %v\n", err)
	os.Exit(1)
}
