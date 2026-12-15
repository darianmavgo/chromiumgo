package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSettingsAndFiles(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "profile", "chromiumgo.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.Get(ctx, "viewport_width"); err != nil || ok {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	if err := s.Set(ctx, "viewport_width", "960"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx, "user_agent", "chromiumgo-test"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Get(ctx, "viewport_width")
	if err != nil || !ok || got != "960" {
		t.Fatalf("get = %q ok=%v err=%v", got, ok, err)
	}
	keys, err := s.Keys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != "user_agent" || keys[1] != "viewport_width" {
		t.Fatalf("keys = %v", keys)
	}
	if err := s.Delete(ctx, "user_agent"); err != nil {
		t.Fatal(err)
	}

	payload := []byte{0x89, 'P', 'N', 'G', 0, 1, 2}
	if err := s.PutFile(ctx, "downloads/mark.png", payload); err != nil {
		t.Fatal(err)
	}
	b, ok, err := s.GetFile(ctx, "downloads/mark.png")
	if err != nil || !ok || string(b) != string(payload) {
		t.Fatalf("file = %v ok=%v err=%v", b, ok, err)
	}
	names, err := s.ListFiles(ctx)
	if err != nil || len(names) != 1 || names[0] != "downloads/mark.png" {
		t.Fatalf("files = %v err=%v", names, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	got, ok, err = s2.Get(ctx, "viewport_width")
	if err != nil || !ok || got != "960" {
		t.Fatalf("reopen get = %q ok=%v err=%v", got, ok, err)
	}
	b, ok, err = s2.GetFile(ctx, "downloads/mark.png")
	if err != nil || !ok || string(b) != string(payload) {
		t.Fatalf("reopen file ok=%v err=%v", ok, err)
	}
}
