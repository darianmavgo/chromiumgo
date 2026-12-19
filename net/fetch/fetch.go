// Package fetch loads http, https, and file URLs. It is the milestone's
// stand-in for Chromium's net/url_request and the URL loader.
package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/darianmavgo/chromiumgo/net/cache"
)

// MaxBody is the largest response body that will be kept.
const MaxBody = 32 << 20

// DefaultUserAgent identifies this engine.
const DefaultUserAgent = "chromiumgo/0.1 (pure Go)"

// Request describes an HTTP(S) or file request (GET, POST, PUT, DELETE, etc.).
type Request struct {
	Method          string
	URL             string
	Header          http.Header
	Body            []byte
	OmitCredentials bool
}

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

// Fetcher performs HTTP(S) and file requests, optionally through an HTTP cache
// and a persistent RFC 6265 cookie jar.
type Fetcher struct {
	Client        *http.Client
	Cache         *cache.Cache
	Cookies       *CookieJar
	UserAgent     string
	uaMu          sync.RWMutex
	Now           func() time.Time
	BlockTrackers bool
	BlockedCount  atomic.Int64
}

// New returns a fetcher with a 30s timeout, in-memory cookie jar, redirect
// handling (up to 15 hops), and the default user agent.
func New() *Fetcher {
	jar := NewCookieJar()
	return &Fetcher{
		Client: &http.Client{
			Timeout: 30 * time.Second,
			Jar:     jar,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 15 {
					return errors.New("stopped after 15 redirects")
				}
				return nil
			},
		},
		Cookies:   jar,
		UserAgent: DefaultUserAgent,
	}
}

// SetCookieJar attaches jar to both Fetcher.Cookies and Fetcher.Client.Jar.
func (f *Fetcher) SetCookieJar(jar *CookieJar) {
	if f == nil {
		return
	}
	f.Cookies = jar
	if f.Client == nil {
		f.Client = &http.Client{Timeout: 30 * time.Second}
	}
	f.Client.Jar = jar
}

func (f *Fetcher) now() time.Time {
	if f != nil && f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Fetcher) client() *http.Client {
	if f != nil && f.Client != nil {
		if f.Cookies != nil && f.Client.Jar == nil {
			f.Client.Jar = f.Cookies
		}
		return f.Client
	}
	return http.DefaultClient
}

// GetUserAgent returns the effective User-Agent string reported to servers.
func (f *Fetcher) GetUserAgent() string {
	if f == nil {
		return DefaultUserAgent
	}
	f.uaMu.RLock()
	ua := f.UserAgent
	f.uaMu.RUnlock()
	if ua != "" {
		return ua
	}
	return DefaultUserAgent
}

// SetUserAgent updates the User-Agent string reported to servers. Preset names
// (e.g. "chrome", "safari", "firefox", "iphone", "chromiumgo") are resolved
// automatically; an empty string resets to DefaultUserAgent.
func (f *Fetcher) SetUserAgent(ua string) string {
	if f == nil {
		return DefaultUserAgent
	}
	resolved := ResolveUserAgent(ua)
	if resolved == "" {
		resolved = DefaultUserAgent
	}
	f.uaMu.Lock()
	f.UserAgent = resolved
	f.uaMu.Unlock()
	return resolved
}

func (f *Fetcher) ua() string {
	return f.GetUserAgent()
}

// Get fetches rawURL using HTTP GET (or file://).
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

// Do executes an arbitrary HTTP(S) request (GET, POST, PUT, PATCH, DELETE)
// with custom headers and request body, sharing the Fetcher's cookie jar and
// redirect policy. Simple headerless GETs delegate to Get() to use HTTP cache.
func (f *Fetcher) Do(ctx context.Context, r Request) (*Response, error) {
	method := strings.ToUpper(strings.TrimSpace(r.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !r.OmitCredentials && method == http.MethodGet && len(r.Header) == 0 && len(r.Body) == 0 {
		return f.Get(ctx, r.URL)
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return nil, fmt.Errorf("fetch: %w", err)
	}
	if u.Scheme == "file" {
		if method != http.MethodGet {
			return nil, fmt.Errorf("fetch: method %s not supported for file://", method)
		}
		return getFile(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("fetch: unsupported scheme %q", u.Scheme)
	}
	if f.BlockTrackers && IsTrackerURL(u.String()) {
		f.BlockedCount.Add(1)
		return &Response{URL: u.String(), StatusCode: 204, Header: http.Header{}}, nil
	}
	var bodyReader io.Reader
	if len(r.Body) > 0 {
		bodyReader = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
	if err != nil {
		return nil, err
	}
	for k, vs := range r.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", f.ua())
	}
	if req.Header.Get("Accept-Language") == "" {
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	applyFetchMetadata(req, false)

	cli := f.client()
	if r.OmitCredentials && cli.Jar != nil {
		cp := *cli
		cp.Jar = nil
		cli = &cp
	}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > MaxBody {
		body = body[:MaxBody]
	}
	finalURL := u.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	res := &Response{
		URL:        finalURL,
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       body,
	}
	if resp.StatusCode >= 400 {
		return res, &StatusError{URL: finalURL, Status: resp.StatusCode}
	}
	return res, nil
}

// applyFetchMetadata populates standard Accept and W3C Fetch Metadata headers
// (Sec-Fetch-Site, Sec-Fetch-Mode, Sec-Fetch-Dest) when not already specified.
func applyFetchMetadata(req *http.Request, isNav bool) {
	if req == nil || req.URL == nil {
		return
	}
	if req.Header.Get("Accept") == "" {
		if isNav {
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,*/*;q=0.8")
		} else {
			req.Header.Set("Accept", "*/*")
		}
	}
	if req.Header.Get("Sec-Fetch-Dest") == "" {
		if isNav || strings.Contains(req.Header.Get("Accept"), "text/html") {
			req.Header.Set("Sec-Fetch-Dest", "document")
		} else {
			req.Header.Set("Sec-Fetch-Dest", "empty")
		}
	}
	if req.Header.Get("Sec-Fetch-Mode") == "" {
		if isNav || req.Header.Get("Sec-Fetch-Dest") == "document" {
			req.Header.Set("Sec-Fetch-Mode", "navigate")
		} else {
			req.Header.Set("Sec-Fetch-Mode", "cors")
		}
	}
	if req.Header.Get("Sec-Fetch-Site") == "" {
		req.Header.Set("Sec-Fetch-Site", fetchSite(req))
	}
	if isNav && req.Header.Get("Sec-Fetch-User") == "" {
		req.Header.Set("Sec-Fetch-User", "?1")
	}
}

func fetchSite(req *http.Request) string {
	src := req.Header.Get("Origin")
	if src == "" {
		src = req.Header.Get("Referer")
	}
	if src == "" {
		return "none"
	}
	su, err := url.Parse(src)
	if err != nil || su.Host == "" {
		return "none"
	}
	if strings.EqualFold(su.Scheme, req.URL.Scheme) && strings.EqualFold(su.Host, req.URL.Host) {
		return "same-origin"
	}
	sh := strings.ToLower(su.Hostname())
	dh := strings.ToLower(req.URL.Hostname())
	if sh == dh || strings.HasSuffix(sh, "."+dh) || strings.HasSuffix(dh, "."+sh) {
		return "same-site"
	}
	return "cross-site"
}

func getFile(u *url.URL) (*Response, error) {
	path := u.Path
	if u.Host != "" && u.Host != "localhost" {
		// On Windows, "file://C:/path" parses the drive letter as u.Host ("C:").
		if len(u.Host) == 2 && u.Host[1] == ':' && ((u.Host[0] >= 'A' && u.Host[0] <= 'Z') || (u.Host[0] >= 'a' && u.Host[0] <= 'z')) {
			path = u.Host + path
		} else {
			return nil, fmt.Errorf("fetch: file host %q is not supported", u.Host)
		}
	} else if len(path) >= 3 && path[0] == '/' && path[2] == ':' && ((path[1] >= 'A' && path[1] <= 'Z') || (path[1] >= 'a' && path[1] <= 'z')) {
		// Standard "file:///C:/path" has a leading slash before the Windows drive letter.
		path = path[1:]
	}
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
	if f.BlockTrackers && IsTrackerURL(u.String()) {
		f.BlockedCount.Add(1)
		return &Response{URL: u.String(), StatusCode: 204, Header: http.Header{}}, nil
	}
	key := cache.Key(u.String())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", f.ua())
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	applyFetchMetadata(req, true)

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
	finalURL := key
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	res := &Response{
		URL:        finalURL,
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       body,
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNonAuthoritativeInfo {
		if f.Cache != nil && !truncated && finalURL == key {
			f.maybeStore(ctx, key, resp, body, req.Header, ent, now)
		}
		return res, nil
	}
	if resp.StatusCode >= 400 {
		return res, &StatusError{URL: finalURL, Status: resp.StatusCode}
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
