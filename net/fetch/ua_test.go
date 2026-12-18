package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestResolveUserAgentPresetsAndCustom(t *testing.T) {
	presets := UserAgentPresets()
	if len(presets) < 5 {
		t.Fatalf("expected built-in presets, got %d", len(presets))
	}
	for _, p := range presets {
		if got := ResolveUserAgent(p.ID); got != p.Value {
			t.Errorf("ResolveUserAgent(%q) = %q, want %q", p.ID, got, p.Value)
		}
		if got := ResolveUserAgent(strings.ToUpper(p.ID)); got != p.Value {
			t.Errorf("ResolveUserAgent(%q) = %q, want %q", strings.ToUpper(p.ID), got, p.Value)
		}
		matched, ok := PresetForUserAgent(p.Value)
		if !ok || matched.ID != p.ID {
			t.Errorf("PresetForUserAgent(%q) = (%+v, %v), want %q", p.Value, matched, ok, p.ID)
		}
	}

	if got := ResolveUserAgent("default"); got != ChromiumGoUserAgent {
		t.Errorf("default = %q, want %q", got, ChromiumGoUserAgent)
	}
	if got := ResolveUserAgent("mobile"); !strings.Contains(got, "iPhone") {
		t.Errorf("mobile alias = %q, expected iPhone UA", got)
	}
	if got := ResolveUserAgent("  MyApp/2.5 (Test)  "); got != "MyApp/2.5 (Test)" {
		t.Errorf("custom = %q, want %q", got, "MyApp/2.5 (Test)")
	}
	if got := ResolveUserAgent("   "); got != "" {
		t.Errorf("empty = %q, want empty", got)
	}
}

func TestFetcherUserAgentHeaderLiveUpdate(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	ctx := context.Background()
	f := New()

	// 1. Default UA
	if _, err := f.Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}

	// 2. Preset by name ("chrome")
	wantChrome := ResolveUserAgent("chrome")
	if got := f.SetUserAgent("chrome"); got != wantChrome {
		t.Fatalf("SetUserAgent(chrome) = %q, want %q", got, wantChrome)
	}
	if _, err := f.Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}

	// 3. Custom UA via Do(POST)
	const customUA = "CustomClient/9.1 (+https://example.org)"
	f.SetUserAgent(customUA)
	if _, err := f.Do(ctx, Request{Method: http.MethodPost, URL: srv.URL, Body: []byte("hi")}); err != nil {
		t.Fatal(err)
	}

	// 4. Reset to DefaultUserAgent
	if got := f.SetUserAgent(""); got != DefaultUserAgent {
		t.Fatalf("reset = %q, want %q", got, DefaultUserAgent)
	}
	if _, err := f.Get(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{DefaultUserAgent, wantChrome, customUA, DefaultUserAgent}
	if len(seen) != len(want) {
		t.Fatalf("seen %d requests (%v), want %d", len(seen), seen, len(want))
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("request %d User-Agent = %q, want %q", i, seen[i], want[i])
		}
	}
}
