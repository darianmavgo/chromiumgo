package profiles

import (
	"context"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/fetch"
)

func TestProfileUserAgentPersistenceAndEnvOverride(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv(EnvUserAgent, "")

	p, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.UserAgent(); got != fetch.DefaultUserAgent {
		t.Fatalf("initial UserAgent = %q, want %q", got, fetch.DefaultUserAgent)
	}

	wantChrome := fetch.ResolveUserAgent("chrome")
	if got, err := p.SetUserAgent(ctx, "chrome"); err != nil || got != wantChrome {
		t.Fatalf("SetUserAgent(chrome) = (%q, %v), want %q", got, err, wantChrome)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen and confirm persisted setting.
	p2, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := p2.UserAgent(); got != wantChrome {
		t.Fatalf("reopened UserAgent = %q, want %q", got, wantChrome)
	}
	_ = p2.Close()

	// Environment variable overrides stored profile setting (and resolves presets).
	t.Setenv(EnvUserAgent, "firefox")
	p3, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	wantFirefox := fetch.ResolveUserAgent("firefox")
	if got := p3.UserAgent(); got != wantFirefox {
		t.Fatalf("env override UserAgent = %q, want %q", got, wantFirefox)
	}

	// Reset clears the stored profile setting.
	t.Setenv(EnvUserAgent, "")
	if got, err := p3.SetUserAgent(ctx, ""); err != nil || got != fetch.DefaultUserAgent {
		t.Fatalf("reset = (%q, %v), want %q", got, err, fetch.DefaultUserAgent)
	}
	_ = p3.Close()

	p4, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p4.Close()
	if got := p4.UserAgent(); got != fetch.DefaultUserAgent {
		t.Fatalf("after reset reopen UserAgent = %q, want %q", got, fetch.DefaultUserAgent)
	}
}
