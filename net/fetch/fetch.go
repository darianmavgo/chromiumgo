// Package fetch loads http, https, and file URLs. It is the milestone's
// stand-in for Chromium's net/url_request and the URL loader.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/net/cache"
)

// MaxBody is the largest response body that will be kept.
const MaxBody = 32 << 20

// DefaultUserAgent identifies this engine.
const DefaultUserAgent = "chromiumgo/0.1 (pure Go)"

// Response is a fetched resource.
type Response struct {
	URL        string
	StatusCode int
	Header     http.Header
	Body       []byte
	FromCache  bool
}

// StatusError is returned for HTTP status codes >= 400. Body is still set.
type StatusError struct {
	URL    string
	Status int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("fetch %s: status %d", e.URL, e.Status)
}

// Fetcher performs GET requests, optionally through an HTTP cache.
type Fetcher struct {
	Client    *http.Client
	Cache     *cache.Cache
	UserAgent string
	Now       func() time.Time
}

// New returns a fetcher with a 30s timeout and the default user agent.
func New() *Fetcher {
	return &Fetcher{
		Client:    &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
	}
}

func (f *Fetcher) now() time.Time {
	if f != nil && f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Fetcher) client() *http.Client {
	if f != nil && f.Client != nil {
		return f.Client
	}
	return http.DefaultClient
}

func (f *Fetcher) ua() string {
	if f != nil && f.UserAgent != "" {
		return f.UserAgent
	}
	return DefaultUserAgent
}

// Get fetches rawURL.
func (f *Fetcher) Get(ctx context.Context, rawURL string) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	switch u.Scheme {
	case "file":
		return getFile(u)
	case "http", "https":
		return f.getHTTP(ctx, u)
	default:
		return nil, fmt.Errorf("fetch: unsupported scheme %q", u.Scheme)
	}
}

func getFile(u *url.URL) (*Response, error) {
	if u.Host != "" && u.Host != "localhost" {
		return nil, fmt.Errorf("fetch: file host %q is not supported", u.Host)
	}
	path := u.Path
	if path == "" {
		return nil, errors.New("fetch: empty file url")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	return &Response{
		URL:        u.String(),
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{sniff(path, b)}},
		Body:       b,
	}, nil
}

func sniff(path string, b []byte) string {
	switch {
	case strings.HasSuffix(strings.ToLower(path), ".html"), strings.HasSuffix(strings.ToLower(path), ".htm"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(strings.ToLower(path), ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(strings.ToLower(path), ".wasm"):
		return "application/wasm"
	case strings.HasSuffix(strings.ToLower(path), ".png"):
		return "image/png"
	case strings.HasSuffix(strings.ToLower(path), ".jpg"), strings.HasSuffix(strings.ToLower(path), ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(strings.ToLower(path), ".gif"):
		return "image/gif"
	case strings.HasSuffix(strings.ToLower(path), ".webp"):
		return "image/webp"
	default:
		return http.DetectContentType(b)
	}
}

func (f *Fetcher) getHTTP(ctx context.Context, u *url.URL) (*Response, error) {
	key := cache.Key(u.String())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.ua())

	var ent *cache.Entry
	if f.Cache != nil {
		got, ok, err := f.Cache.Lookup(ctx, key)
		if err == nil && ok && cache.VaryMatches(got.Vary, req.Header) {
			ent = got
		}
	}
	now := f.now()
	if ent != nil && now.Before(ent.FreshUntil) {
		_ = f.Cache.Touch(ctx, key, now)
		return fromEntry(ent), nil
	}
	if ent != nil {
		if ent.ETag != "" {
			req.Header.Set("If-None-Match", ent.ETag)
		}
		if ent.LastModified != "" {
			req.Header.Set("If-Modified-Since", ent.LastModified)
		}
	}

	resp, err := f.client().Do(req)
	if err != nil {
		if ent != nil && !ent.MustRevalidate {
			return fromEntry(ent), nil
		}
		return nil, err
	}
	defer resp.Body.Close()

	if ent != nil && resp.StatusCode == http.StatusNotModified {
		apply304(ent, resp.Header, now)
		if f.Cache != nil {
			_ = f.Cache.UpdateMeta(ctx, ent, now)
		}
		return fromEntry(ent), nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	truncated := int64(len(body)) > MaxBody
	if truncated {
		body = body[:MaxBody]
	}
	res := &Response{
		URL:        key,
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       body,
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNonAuthoritativeInfo {
		if f.Cache != nil && !truncated {
			f.maybeStore(ctx, key, resp, body, req.Header, ent, now)
		}
		return res, nil
	}
	if resp.StatusCode >= 400 {
		return res, &StatusError{URL: key, Status: resp.StatusCode}
	}
	return res, nil
}

func (f *Fetcher) maybeStore(ctx context.Context, key string, resp *http.Response, body []byte, req http.Header, prev *cache.Entry, now time.Time) {
	p := cache.PolicyFor(resp.StatusCode, resp.Header, now)
	useful := p.FreshUntil.After(now) || resp.Header.Get("ETag") != "" || resp.Header.Get("Last-Modified") != ""
	max := f.Cache.MaxBytes
	if max <= 0 {
		max = cache.DefaultMaxBytes
	}
	if p.Store && useful && int64(len(body)) <= max/8 {
		e := &cache.Entry{
			URL:            key,
			Status:         resp.StatusCode,
			Header:         resp.Header.Clone(),
			Body:           append([]byte(nil), body...),
			ETag:           resp.Header.Get("ETag"),
			LastModified:   resp.Header.Get("Last-Modified"),
			FreshUntil:     p.FreshUntil,
			MustRevalidate: p.MustRevalidate,
			Vary:           cache.VaryOf(resp.Header, req),
		}
		_ = f.Cache.Store(ctx, e, now)
		return
	}
	if prev != nil {
		_ = f.Cache.Delete(ctx, key)
	}
}

func apply304(ent *cache.Entry, h http.Header, now time.Time) {
	merged := ent.Header.Clone()
	if merged == nil {
		merged = make(http.Header)
	}
	for k, v := range h {
		merged[k] = append([]string(nil), v...)
	}
	if merged.Get("Last-Modified") == "" && ent.LastModified != "" {
		merged.Set("Last-Modified", ent.LastModified)
	}
	p := cache.PolicyFor(http.StatusOK, merged, now)
	ent.Header = merged
	ent.FreshUntil = p.FreshUntil
	ent.MustRevalidate = p.MustRevalidate
	if et := h.Get("ETag"); et != "" {
		ent.ETag = et
	}
	if lm := h.Get("Last-Modified"); lm != "" {
		ent.LastModified = lm
	}
	ent.Status = http.StatusOK
}

func fromEntry(e *cache.Entry) *Response {
	h := e.Header
	if h == nil {
		h = make(http.Header)
	}
	return &Response{
		URL:        e.URL,
		StatusCode: e.Status,
		Header:     h.Clone(),
		Body:       append([]byte(nil), e.Body...),
		FromCache:  true,
	}
}
