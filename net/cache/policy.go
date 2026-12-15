// HTTP cache freshness follows the private-cache rules in
// github.com/darianmavgo/godeep apps/gofar/httpcache.go (itself a
// reimplementation of Chromium net/http/http_cache and
// HttpResponseHeaders), stored here in SQLite instead of godeep's
// settings.HashCache.
package cache

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Policy is what a private cache may do with one response.
type Policy struct {
	Store          bool
	FreshUntil     time.Time
	MustRevalidate bool
}

// PolicyFor reads Cache-Control, Pragma, Expires, Date, Age, and Vary.
// status is the response status. now is when the response was received.
func PolicyFor(status int, h http.Header, now time.Time) Policy {
	if status != http.StatusOK && status != http.StatusNonAuthoritativeInfo {
		return Policy{}
	}
	cc := parseCacheControl(h.Values("Cache-Control"))
	if _, ok := cc["no-store"]; ok {
		return Policy{}
	}
	if strings.TrimSpace(h.Get("Vary")) == "*" {
		return Policy{}
	}
	p := Policy{Store: true}
	_, p.MustRevalidate = cc["must-revalidate"]
	if _, ok := cc["no-cache"]; ok {
		return p
	}
	if len(cc) == 0 && strings.Contains(strings.ToLower(h.Get("Pragma")), "no-cache") {
		return p
	}
	date := now
	if d, err := http.ParseTime(h.Get("Date")); err == nil {
		date = d
	}
	age := time.Duration(0)
	if a, err := strconv.Atoi(h.Get("Age")); err == nil && a > 0 {
		age = time.Duration(a) * time.Second
	}
	if v, ok := cc["max-age"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			p.FreshUntil = now.Add(time.Duration(n)*time.Second - age)
		}
		return p
	}
	if e := h.Get("Expires"); e != "" {
		if t, err := http.ParseTime(e); err == nil {
			p.FreshUntil = now.Add(t.Sub(date) - age)
		}
		return p
	}
	if lm, err := http.ParseTime(h.Get("Last-Modified")); err == nil && lm.Before(date) {
		p.FreshUntil = now.Add(date.Sub(lm)/10 - age)
	}
	return p
}

func parseCacheControl(vals []string) map[string]string {
	cc := map[string]string{}
	for _, v := range vals {
		for _, d := range strings.Split(v, ",") {
			name, val, _ := strings.Cut(strings.TrimSpace(d), "=")
			if name == "" {
				continue
			}
			cc[strings.ToLower(name)] = strings.Trim(strings.TrimSpace(val), `"`)
		}
	}
	return cc
}

// Key is u without its fragment and userinfo, matching gofar's cache key.
func Key(raw string) string {
	p, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	p.Fragment, p.RawFragment, p.User = "", "", nil
	return p.String()
}

// VaryOf records the request header values named by the response Vary.
func VaryOf(resp, req http.Header) map[string]string {
	var names []string
	for _, v := range resp.Values("Vary") {
		for _, n := range strings.Split(v, ",") {
			if n = http.CanonicalHeaderKey(strings.TrimSpace(n)); n != "" && n != "*" {
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	m := map[string]string{}
	for _, n := range names {
		m[n] = req.Get(n)
	}
	return m
}

// VaryMatches reports whether req carries the same Vary values as stored.
func VaryMatches(stored map[string]string, req http.Header) bool {
	for n, v := range stored {
		if req.Get(n) != v {
			return false
		}
	}
	return true
}
