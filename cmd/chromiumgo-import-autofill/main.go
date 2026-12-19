// Command chromiumgo-import-autofill imports non-secret form autofill and
// address/contact entries from a local Google Chrome "Web Data" SQLite database
// on macOS into ChromiumGo's profile store (~/.chromiumgo/chromiumgo.db).
//
// Passwords, credit cards, IBANs, and macOS Keychain secrets are never read.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/profiles"
	"github.com/darianmavgo/chromiumgo/store"
	_ "modernc.org/sqlite"
)

// Chrome Autofill ServerFieldType codes for non-secret address/contact fields.
var chromeFieldTypeNames = map[int]string{
	3:  "given-name",     // NAME_FIRST
	4:  "additional-name", // NAME_MIDDLE
	5:  "family-name",    // NAME_LAST
	7:  "name",           // NAME_FULL
	9:  "email",          // EMAIL_ADDRESS
	14: "tel",            // PHONE_HOME_WHOLE_NUMBER
	30: "street-address", // ADDRESS_HOME_LINE1
	31: "address-line2",  // ADDRESS_HOME_LINE2
	33: "address-level2", // ADDRESS_HOME_CITY
	34: "address-level1", // ADDRESS_HOME_STATE
	35: "postal-code",    // ADDRESS_HOME_ZIP
	36: "country",        // ADDRESS_HOME_COUNTRY
	60: "organization",   // COMPANY_NAME
	77: "street-address", // ADDRESS_HOME_STREET_ADDRESS
}

func defaultChromeBaseDir() string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(localAppData, "Google", "Chrome", "User Data")
	case "linux":
		return filepath.Join(home, ".config", "google-chrome")
	default:
		return filepath.Join(home, "Library", "Application Support", "Google", "Chrome")
	}
}

type setFlags []string

func (s *setFlags) String() string     { return strings.Join(*s, ",") }
func (s *setFlags) Set(v string) error { *s = append(*s, v); return nil }

func isSensitiveField(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range []string{"pass", "pwd", "secret", "token", "cvv", "cvc", "cc-", "card", "credit", "iban", "ssn", "pin", "otp", "totp"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

func tableExists(db *sql.DB, name string) bool {
	var found string
	err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&found)
	return err == nil && found == name
}

type importStats struct {
	FormEntries    int
	AddressEntries int
	Skipped        int
}

func importFromWebData(ctx context.Context, webDataPath string, st *store.Store, dryRun bool) (importStats, error) {
	var stats importStats
	tmpDir, err := os.MkdirTemp("", "cgo-chrome-af-*")
	if err != nil {
		return stats, err
	}
	defer os.RemoveAll(tmpDir)

	dstDB := filepath.Join(tmpDir, "Web Data")
	if err := copyFile(webDataPath, dstDB); err != nil {
		return stats, fmt.Errorf("copy Web Data: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = copyFile(webDataPath+suffix, dstDB+suffix)
	}

	db, err := sql.Open("sqlite", dstDB)
	if err != nil {
		return stats, fmt.Errorf("open copied Web Data: %w", err)
	}
	defer db.Close()

	// 1. Plain form autofill table: name, value, count, date_last_used.
	if tableExists(db, "autofill") {
		rows, err := db.QueryContext(ctx, `SELECT name, value, count, date_last_used FROM autofill`)
		if err != nil {
			return stats, fmt.Errorf("query autofill: %w", err)
		}
		for rows.Next() {
			var name, val string
			var count int
			var lastUsed int64
			if err := rows.Scan(&name, &val, &count, &lastUsed); err != nil {
				continue
			}
			if strings.TrimSpace(name) == "" || strings.TrimSpace(val) == "" || isSensitiveField(name) {
				stats.Skipped++
				continue
			}
			if !dryRun {
				if err := st.UpsertAutofill(ctx, store.AutofillEntry{
					Name:     name,
					Value:    val,
					Count:    count,
					LastUsed: lastUsed,
					Source:   "chrome-autofill",
				}); err != nil {
					rows.Close()
					return stats, err
				}
			}
			stats.FormEntries++
		}
		_ = rows.Close()
	}

	// 2. Modern Chrome address/contact token tables (Chrome 115+).
	for _, tbl := range []string{"local_addresses_type_tokens", "contact_info_type_tokens"} {
		if !tableExists(db, tbl) {
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT type, value FROM `+tbl)
		if err != nil {
			continue
		}
		for rows.Next() {
			var ftype int
			var val string
			if err := rows.Scan(&ftype, &val); err != nil {
				continue
			}
			fieldName, ok := chromeFieldTypeNames[ftype]
			val = strings.TrimSpace(val)
			if !ok || val == "" {
				continue
			}
			if !dryRun {
				if err := st.UpsertAutofill(ctx, store.AutofillEntry{
					Name:   fieldName,
					Value:  val,
					Count:  5,
					Source: "chrome-" + tbl,
				}); err != nil {
					rows.Close()
					return stats, err
				}
			}
			stats.AddressEntries++
		}
		_ = rows.Close()
	}

	// 3. Legacy Chrome address tables (autofill_profile_emails / phones / names).
	legacy := []struct {
		table, col, field string
	}{
		{"autofill_profile_emails", "email", "email"},
		{"autofill_profile_phones", "number", "tel"},
		{"autofill_profile_names", "full_name", "name"},
		{"autofill_profile_names", "first_name", "given-name"},
		{"autofill_profile_names", "last_name", "family-name"},
	}
	for _, lg := range legacy {
		if !tableExists(db, lg.table) {
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT `+lg.col+` FROM `+lg.table)
		if err != nil {
			continue
		}
		for rows.Next() {
			var val sql.NullString
			if err := rows.Scan(&val); err != nil || !val.Valid {
				continue
			}
			s := strings.TrimSpace(val.String)
			if s == "" {
				continue
			}
			if !dryRun {
				if err := st.UpsertAutofill(ctx, store.AutofillEntry{
					Name:   lg.field,
					Value:  s,
					Count:  5,
					Source: "chrome-" + lg.table,
				}); err != nil {
					rows.Close()
					return stats, err
				}
			}
			stats.AddressEntries++
		}
		_ = rows.Close()
	}

	return stats, nil
}

func listChromeProfiles(baseDir string) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read %s: %v\n", baseDir, err)
		os.Exit(1)
	}
	fmt.Printf("Chrome profiles in %s:\n", baseDir)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		wd := filepath.Join(baseDir, e.Name(), "Web Data")
		if info, err := os.Stat(wd); err == nil && !info.IsDir() {
			fmt.Printf("  - %s (%d bytes)\n", e.Name(), info.Size())
		}
	}
}

func main() {
	chromeProfile := flag.String("chrome-profile", "Default", "Chrome profile directory name (e.g. Default, Profile 1)")
	webDataPath := flag.String("web-data", "", "explicit path to Chrome 'Web Data' SQLite file")
	listProfs := flag.Bool("list-profiles", false, "list available local Chrome profiles with Web Data")
	cgoProfile := flag.String("profile", "", "ChromiumGo profile directory (default ~/.chromiumgo)")
	dryRun := flag.Bool("dry-run", false, "inspect and count entries without writing to ChromiumGo store")
	var manualEntries setFlags
	flag.Var(&manualEntries, "set", "manually insert non-secret autofill entry as name=value (repeatable)")
	flag.Parse()

	if len(manualEntries) > 0 {
		profDir := profiles.Dir(*cgoProfile)
		dbPath := filepath.Join(profDir, "chromiumgo.db")
		st, err := store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open ChromiumGo store %s: %v\n", dbPath, err)
			os.Exit(1)
		}
		defer st.Close()
		ctx := context.Background()
		added := 0
		now := time.Now().Unix()
		for _, kv := range manualEntries {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				fmt.Fprintf(os.Stderr, "invalid --set %q (want name=value)\n", kv)
				os.Exit(2)
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if store.IsSensitiveAutofill(k, v) {
				fmt.Fprintf(os.Stderr, "refused sensitive autofill field %q\n", k)
				continue
			}
			if err := st.UpsertAutofill(ctx, store.AutofillEntry{
				Name:     k,
				Value:    v,
				Count:    10,
				LastUsed: now,
				Source:   "cli-set",
			}); err != nil {
				fmt.Fprintf(os.Stderr, "upsert %q: %v\n", k, err)
				os.Exit(1)
			}
			added++
		}
		total, _ := st.AutofillCount(ctx)
		fmt.Printf("Saved %d manual autofill entries into %s (%d total).\n", added, dbPath, total)
		return
	}

	baseDir := defaultChromeBaseDir()
	if *listProfs {
		listChromeProfiles(baseDir)
		return
	}

	wd := *webDataPath
	if wd == "" {
		wd = filepath.Join(baseDir, *chromeProfile, "Web Data")
	}
	if _, err := os.Stat(wd); err != nil {
		fmt.Fprintf(os.Stderr, "Chrome Web Data not found at %s: %v\n", wd, err)
		fmt.Fprintln(os.Stderr, "Tip: run with --list-profiles or pass --web-data /path/to/Web Data")
		os.Exit(1)
	}

	profDir := profiles.Dir(*cgoProfile)
	dbPath := filepath.Join(profDir, "chromiumgo.db")
	var st *store.Store
	var err error
	if !*dryRun {
		st, err = store.Open(dbPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open ChromiumGo store %s: %v\n", dbPath, err)
			os.Exit(1)
		}
		defer st.Close()
	}

	ctx := context.Background()
	stats, err := importFromWebData(ctx, wd, st, *dryRun)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import failed: %v\n", err)
		os.Exit(1)
	}

	mode := "Imported"
	if *dryRun {
		mode = "Dry-run found"
	}
	fmt.Printf("%s %d form autofill entries and %d address/contact entries (skipped %d sensitive/empty) from %s\n",
		mode, stats.FormEntries, stats.AddressEntries, stats.Skipped, wd)
	if !*dryRun {
		total, _ := st.AutofillCount(ctx)
		fmt.Printf("ChromiumGo store %s now holds %d total autofill entries.\n", dbPath, total)
	}
}
