package cache

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestPolicyFor(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h := make(http.Header)
	h.Set("Cache-Control", "max-age=60")
	p := PolicyFor(200, h, now)
	if !p.Store || !p.FreshUntil.Equal(now.Add(60*time.Second)) {
		t.Fatalf("max-age: %+v", p)
	}

	h = make(http.Header)
	h.Set("Cache-Control", "no-store")
	if p := PolicyFor(200, h, now); p.Store {
		t.Fatal("no-store should not be stored")
	}

	h = make(http.Header)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", `"v"`)
	p = PolicyFor(200, h, now)
	if !p.Store || !p.FreshUntil.IsZero() {
		t.Fatalf("no-cache: %+v", p)
	}

	h = make(http.Header)
	h.Set("Expires", now.Add(time.Hour).Format(http.TimeFormat))
	h.Set("Date", now.Format(http.TimeFormat))
	p = PolicyFor(200, h, now)
	if !p.FreshUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("expires: %s", p.FreshUntil)
	}

	h = make(http.Header)
	h.Set("Cache-Control", "max-age=10, must-revalidate")
	p = PolicyFor(200, h, now)
	if !p.MustRevalidate || !p.Store {
		t.Fatalf("must-revalidate: %+v", p)
	}

	if p := PolicyFor(404, h, now); p.Store {
		t.Fatal("404 stored")
	}
}

func TestStoreRoundTripAndEvict(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	c, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	c.MaxBytes = 8
	now := time.Now()
	h := make(http.Header)
	h.Set("Content-Type", "text/plain")
	h.Set("ETag", `"a"`)
	e := &Entry{
		URL:        "https://example.com/a",
		Status:     200,
		Header:     h,
		Body:       []byte("hello"),
		ETag:       `"a"`,
		FreshUntil: now.Add(time.Minute),
		Vary:       map[string]string{"Accept": "text/html"},
	}
	if err := c.Store(ctx, e, now); err != nil {
		t.Fatal(err)
	}
	// Second, larger-than-budget entry forces eviction of the first when
	// the total exceeds MaxBytes. Each body is stored first; evict runs
	// after. A single body bigger than the budget is still inserted, then
	// evict deletes down toward 95% — both may be removed if each is
	// larger than the target. Use a budget that keeps the newest only.
	c.MaxBytes = 20
	e2 := &Entry{
		URL:        "https://example.com/b",
		Status:     200,
		Header:     h,
		Body:       []byte("0123456789abcdef"), // 16 bytes
		FreshUntil: now.Add(time.Minute),
	}
	if err := c.Store(ctx, e2, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := c.Lookup(ctx, e.URL); err != nil || ok {
		t.Fatalf("old entry should be evicted, ok=%v err=%v", ok, err)
	}
	got, ok, err := c.Lookup(ctx, e2.URL)
	if err != nil || !ok || string(got.Body) != string(e2.Body) {
		t.Fatalf("lookup b ok=%v err=%v body=%q", ok, err, body(got))
	}

	got, ok, err = func() (*Entry, bool, error) {
		c.MaxBytes = 1 << 20
		if err := c.Store(ctx, e, now); err != nil {
			t.Fatal(err)
		}
		return c.Lookup(ctx, e.URL)
	}()
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	if got.ETag != `"a"` || got.Header.Get("Content-Type") != "text/plain" {
		t.Fatalf("meta = %+v", got)
	}
	if !VaryMatches(got.Vary, header("Accept", "text/html")) || VaryMatches(got.Vary, header("Accept", "image/png")) {
		t.Fatalf("vary = %v", got.Vary)
	}
}

func header(k, v string) http.Header {
	h := make(http.Header)
	h.Set(k, v)
	return h
}

func body(e *Entry) string {
	if e == nil {
		return ""
	}
	return string(e.Body)
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	return db
}

func TestKeyStripsFragmentAndUser(t *testing.T) {
	got := Key("https://user:pw@example.com/a/b?q=1#frag")
	if got != "https://example.com/a/b?q=1" {
		t.Fatal(got)
	}
}
