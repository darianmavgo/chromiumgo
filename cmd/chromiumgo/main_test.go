package main

import (
	"context"
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/fetch"
	profilepkg "github.com/darianmavgo/chromiumgo/profiles"
)

func TestSplitFlagsAllowsFlagsAfterURL(t *testing.T) {
	flags, pos := splitFlags(
		[]string{"examples/hello/index.html", "-o", "out.png", "--no-js", "--width", "800", "--profile=dir"},
		[]string{"o", "width", "profile"},
		[]string{"no-js"},
	)
	if len(pos) != 1 || pos[0] != "examples/hello/index.html" {
		t.Fatalf("pos %v", pos)
	}
	if strings.Join(flags, " ") != "-o out.png --no-js --width 800 --profile=dir" {
		t.Fatalf("flags %v", flags)
	}
}

func TestUserAgentCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(profilepkg.EnvUserAgent, "")

	if code := runUserAgent([]string{"presets"}); code != 0 {
		t.Fatalf("presets exited %d", code)
	}
	if code := runUserAgent([]string{"set", "chrome", "--profile", dir}); code != 0 {
		t.Fatalf("set chrome exited %d", code)
	}

	ctx := context.Background()
	p, err := profilepkg.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	wantChrome := fetch.ResolveUserAgent("chrome")
	if got := p.UserAgent(); got != wantChrome {
		t.Fatalf("profile UA = %q, want %q", got, wantChrome)
	}
	_ = p.Close()

	if code := runUserAgent([]string{"reset", "--profile", dir}); code != 0 {
		t.Fatalf("reset exited %d", code)
	}
	p2, err := profilepkg.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	if got := p2.UserAgent(); got != fetch.DefaultUserAgent {
		t.Fatalf("after reset UA = %q, want %q", got, fetch.DefaultUserAgent)
	}
}
