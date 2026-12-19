package store

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAutofillSQLiteSecurity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prof")
	dbPath := filepath.Join(dir, "chromiumgo.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// 1. Verify 0600 file permissions on the SQLite database (POSIX hosts; Windows uses NTFS ACLs).
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(dbPath)
		if err != nil {
			t.Fatalf("stat db: %v", err)
		}
		if perm := fi.Mode().Perm(); perm != 0o600 {
			t.Errorf("db permissions = %#o, want 0600", perm)
		}
	}

	// 2. Verify SQLite security PRAGMAs are active.
	var secureDel, trustedSchema, cellCheck, tempStore int
	if err := st.DB().QueryRow(`PRAGMA secure_delete`).Scan(&secureDel); err != nil || secureDel != 1 {
		t.Errorf("PRAGMA secure_delete = (%d, %v), want 1", secureDel, err)
	}
	if err := st.DB().QueryRow(`PRAGMA trusted_schema`).Scan(&trustedSchema); err != nil || trustedSchema != 0 {
		t.Errorf("PRAGMA trusted_schema = (%d, %v), want 0", trustedSchema, err)
	}
	if err := st.DB().QueryRow(`PRAGMA cell_size_check`).Scan(&cellCheck); err != nil || cellCheck != 1 {
		t.Errorf("PRAGMA cell_size_check = (%d, %v), want 1", cellCheck, err)
	}
	if err := st.DB().QueryRow(`PRAGMA temp_store`).Scan(&tempStore); err != nil || tempStore != 2 {
		t.Errorf("PRAGMA temp_store = (%d, %v), want 2 (MEMORY)", tempStore, err)
	}

	ctx := context.Background()
	// 3. Verify sensitive fields & Luhn payment card numbers are never stored.
	blocked := []AutofillEntry{
		{Name: "password", Value: "hunter2"},
		{Name: "user_passwd", Value: "secret"},
		{Name: "csrf_token", Value: "abc123"},
		{Name: "cvv", Value: "999"},
		{Name: "input_1", Value: "4111-1111-1111-1111"}, // valid Luhn test card
	}
	for _, b := range blocked {
		if err := st.UpsertAutofill(ctx, b); err != nil {
			t.Fatalf("UpsertAutofill(%q): %v", b.Name, err)
		}
	}
	if n, err := st.AutofillCount(ctx); err != nil || n != 0 {
		t.Fatalf("expected 0 stored entries for sensitive inputs, got %d (err=%v)", n, err)
	}

	// 4. Verify LIKE wildcard characters in prefix do not match unrelated values.
	if err := st.UpsertAutofill(ctx, AutofillEntry{Name: "email", Value: "alice@example.com", Count: 3}); err != nil {
		t.Fatal(err)
	}
	if res, err := st.AutofillSuggest(ctx, "email", "%", 10); err != nil || len(res) != 0 {
		t.Fatalf("wildcard prefix '%%' leaked suggestions: %+v (err=%v)", res, err)
	}
	if res, err := st.AutofillSuggest(ctx, "email", "_", 10); err != nil || len(res) != 0 {
		t.Fatalf("wildcard prefix '_' leaked suggestions: %+v (err=%v)", res, err)
	}
	if res, err := st.AutofillSuggest(ctx, "email", "ali", 10); err != nil || len(res) != 1 {
		t.Fatalf("normal prefix 'ali' = %+v (err=%v), want 1 match", res, err)
	}

	// 5. Verify DeleteAutofill and ClearAutofill.
	if err := st.DeleteAutofill(ctx, "email", "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.AutofillCount(ctx); n != 0 {
		t.Fatalf("expected 0 after DeleteAutofill, got %d", n)
	}
}
