package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/cache"
	"github.com/darianmavgo/chromiumgo/store"
)

func TestFileURL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "page.html")
	if err := os.WriteFile(path, []byte("<p>hi</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := New().Get(context.Background(), "file://"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Body) != "<p>hi</p>" || res.StatusCode != 200 {
		t.Fatalf("%d %q", res.StatusCode, res.Body)
	}
}

func TestHTTPCacheFreshAndRevalidate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		switch r.URL.Path {
		case "/fresh":
			w.Header().Set("Cache-Control", "max-age=3600")
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("fresh-body"))
		case "/etag":
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Cache-Control", "max-age=0")
			if r.Header.Get("If-None-Match") == `"v1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_, _ = w.Write([]byte("etag-body"))
		default:
			http.NotFound(w, r)
		}
		_ = n
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "chromiumgo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, err := cache.Open(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	f := New()
	f.Cache = c
	ctx := context.Background()

	res, err := f.Get(ctx, srv.URL+"/fresh")
	if err != nil || string(res.Body) != "fresh-body" || res.FromCache {
		t.Fatalf("first fresh: %+v %v", res, err)
	}
	res, err = f.Get(ctx, srv.URL+"/fresh")
	if err != nil || string(res.Body) != "fresh-body" || !res.FromCache {
		t.Fatalf("second fresh: fromCache=%v err=%v body=%q", res != nil && res.FromCache, err, body(res))
	}

	before := hits.Load()
	res, err = f.Get(ctx, srv.URL+"/etag")
	if err != nil || string(res.Body) != "etag-body" {
		t.Fatalf("etag first: %v %q", err, body(res))
	}
	res, err = f.Get(ctx, srv.URL+"/etag")
	if err != nil || string(res.Body) != "etag-body" || !res.FromCache {
		t.Fatalf("etag second: fromCache=%v err=%v body=%q", res != nil && res.FromCache, err, body(res))
	}
	if hits.Load() != before+2 {
		t.Fatalf("etag should have hit the server twice (200 then 304), hits=%d before=%d", hits.Load(), before)
	}
}

func TestNoStoreRefetches(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("x"))
	}))
	defer srv.Close()
	st, err := store.Open(filepath.Join(t.TempDir(), "chromiumgo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c, err := cache.Open(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	f := New()
	f.Cache = c
	for i := 0; i < 2; i++ {
		if _, err := f.Get(context.Background(), srv.URL); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("hits=%d", hits.Load())
	}
}

func body(r *Response) string {
	if r == nil {
		return ""
	}
	return string(r.Body)
}
