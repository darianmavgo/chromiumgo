package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/darianmavgo/chromiumgo/store"
	_ "modernc.org/sqlite"
)

func TestImportFromChromeWebData(t *testing.T) {
	dir := t.TempDir()
	wdPath := filepath.Join(dir, "Web Data")
	cdb, err := sql.Open("sqlite", wdPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = cdb.Exec(`
		CREATE TABLE autofill (name TEXT, value TEXT, count INTEGER, date_last_used INTEGER);
		INSERT INTO autofill VALUES ('email', 'alice@example.com', 12, 1700000000);
		INSERT INTO autofill VALUES ('city', 'San Francisco', 4, 1700000100);
		INSERT INTO autofill VALUES ('password', 'should-be-skipped', 9, 1700000200);
		INSERT INTO autofill VALUES ('cc-number', '4111111111111111', 1, 1700000200);
		CREATE TABLE local_addresses_type_tokens (guid TEXT, type INTEGER, value TEXT);
		INSERT INTO local_addresses_type_tokens VALUES ('g1', 7, 'Alice Example');
		INSERT INTO local_addresses_type_tokens VALUES ('g1', 9, 'alice@example.com');
		INSERT INTO local_addresses_type_tokens VALUES ('g1', 35, '94107');
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = cdb.Close()

	st, err := store.Open(filepath.Join(dir, "chromiumgo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()
	stats, err := importFromWebData(ctx, wdPath, st, false)
	if err != nil {
		t.Fatalf("importFromWebData: %v", err)
	}
	if stats.FormEntries != 2 || stats.AddressEntries != 3 || stats.Skipped != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	emails, err := st.AutofillSuggest(ctx, "email", "ali", 5)
	if err != nil || len(emails) != 1 || emails[0].Value != "alice@example.com" || emails[0].Count != 12 {
		t.Fatalf("email suggest = %+v, err=%v", emails, err)
	}
	pwds, err := st.AutofillSuggest(ctx, "password", "", 5)
	if err != nil || len(pwds) != 0 {
		t.Fatalf("expected password field skipped, got %+v", pwds)
	}
	zips, err := st.AutofillSuggest(ctx, "postal-code", "941", 5)
	if err != nil || len(zips) != 1 || zips[0].Value != "94107" {
		t.Fatalf("postal-code suggest = %+v, err=%v", zips, err)
	}
}
