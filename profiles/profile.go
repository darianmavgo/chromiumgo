// Package profiles opens a browser profile: one SQLite file (chromiumgo.db)
// holding settings, files and the HTTP cache, and a fetcher configured
// from it.
package profiles

import (
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/darianmavgo/chromiumgo/net/cache"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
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
	if ua, ok, _ := st.Get(ctx, "user_agent"); ok && ua != "" {
		f.UserAgent = ua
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
