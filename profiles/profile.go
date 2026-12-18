// Package profiles opens a browser profile: one SQLite file (chromiumgo.db)
// holding settings, files and the HTTP cache, and a fetcher configured
// from it.
package profiles

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/darianmavgo/chromiumgo/net/cache"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
)

const (
	// SettingUserAgent is the SQLite settings key for the configured User-Agent.
	SettingUserAgent = "user_agent"
	// EnvUserAgent is the environment variable that overrides the profile User-Agent.
	EnvUserAgent = "CHROMIUMGO_USER_AGENT"
)

// Profile is an open profile.
type Profile struct {
	Dir     string
	Store   *store.Store
	Cache   *cache.Cache
	Fetcher *fetch.Fetcher
}

// Dir is the profile directory: flag if set, else $CHROMIUMGO_PROFILE,
// else ~/.chromiumgo.
func Dir(flag string) string {
	if flag != "" {
		return flag
	}
	if p := os.Getenv("CHROMIUMGO_PROFILE"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".chromiumgo"
	}
	return filepath.Join(home, ".chromiumgo")
}

// Open opens (creating if needed) the profile in dir. The fetcher uses the
// cache and the user_agent and cache.max_bytes settings.
func Open(ctx context.Context, dir string) (*Profile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	st, err := store.Open(filepath.Join(dir, "chromiumgo.db"))
	if err != nil {
		return nil, err
	}
	c, err := cache.Open(st.DB())
	if err != nil {
		st.Close()
		return nil, err
	}
	f := fetch.New()
	f.Cache = c
	if jar, err := fetch.OpenCookieJar(st.DB()); err == nil {
		f.SetCookieJar(jar)
	}
	if ua, ok, _ := st.Get(ctx, SettingUserAgent); ok && strings.TrimSpace(ua) != "" {
		f.SetUserAgent(ua)
	}
	if envUA := strings.TrimSpace(os.Getenv(EnvUserAgent)); envUA != "" {
		f.SetUserAgent(envUA)
	}
	if v, ok, _ := st.Get(ctx, "cache.max_bytes"); ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			c.MaxBytes = n
		}
	}
	return &Profile{Dir: dir, Store: st, Cache: c, Fetcher: f}, nil
}

// Close closes the database.
func (p *Profile) Close() error { return p.Store.Close() }

// Float reads a numeric setting.
func (p *Profile) Float(ctx context.Context, key string) (float64, bool) {
	v, ok, _ := p.Store.Get(ctx, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseFloat(v, 64)
	return n, err == nil
}

// UserAgent returns the effective User-Agent configured on the profile's fetcher.
func (p *Profile) UserAgent() string {
	if p == nil || p.Fetcher == nil {
		return fetch.DefaultUserAgent
	}
	return p.Fetcher.GetUserAgent()
}

// SetUserAgent resolves ua (accepting preset names like "chrome", "safari",
// "firefox", "iphone", "chromiumgo", "default" or a custom string), updates
// the profile's fetcher, and persists it in the profile store. Passing "" or
// "default" clears the stored override and resets the fetcher to DefaultUserAgent.
func (p *Profile) SetUserAgent(ctx context.Context, ua string) (string, error) {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" || strings.EqualFold(trimmed, "default") {
		if p.Store != nil {
			if err := p.Store.Delete(ctx, SettingUserAgent); err != nil {
				return "", err
			}
		}
		if p.Fetcher != nil {
			return p.Fetcher.SetUserAgent(""), nil
		}
		return fetch.DefaultUserAgent, nil
	}
	resolved := fetch.ResolveUserAgent(trimmed)
	if p.Store != nil {
		if err := p.Store.Set(ctx, SettingUserAgent, resolved); err != nil {
			return "", err
		}
	}
	if p.Fetcher != nil {
		return p.Fetcher.SetUserAgent(resolved), nil
	}
	return resolved, nil
}
