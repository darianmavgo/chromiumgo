// Package store is chromiumgo's profile store: string settings and named
// files in one SQLite database.
//
// Darian's GitHub accounts (github.com/darianmavgo and github.com/darianhickman)
// have no importable Go module named store. Public repo listings, pkg.go.dev,
// and GitHub code search show only app-specific files such as
// backtestgosqlite/pkg/strateval/store.go, not a config/file library.
// github.com/darianmavgo/store is not visible to the GitHub API (no public
// repository). This package is the in-repo store for that reason, backed by
// the same CGO-free driver as the HTTP cache (modernc.org/sqlite) so a
// profile is a single chromiumgo.db file.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // CGO-free SQLite driver
)

// Store is a key/value settings table plus a named-file table.
type Store struct {
	db   *sql.DB
	path string
}

// Open creates or opens the SQLite database at path, creating parent
// directories as needed.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("store: empty path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, path: path}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// Tighten file permissions on the SQLite database and any journal/WAL sidecars.
	for _, p := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		_ = os.Chmod(p, 0o600)
	}
	return s, nil
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
		PRAGMA busy_timeout = 5000;
		PRAGMA trusted_schema = OFF;
		PRAGMA secure_delete = ON;
		PRAGMA cell_size_check = ON;
		PRAGMA foreign_keys = ON;
		PRAGMA temp_store = MEMORY;
		CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS files (
			name    TEXT PRIMARY KEY,
			data    BLOB NOT NULL,
			updated INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS local_storage (
			origin TEXT NOT NULL,
			key    TEXT NOT NULL,
			value  TEXT NOT NULL,
			PRIMARY KEY (origin, key)
		);
		CREATE TABLE IF NOT EXISTS autofill (
			name      TEXT NOT NULL CHECK(length(name) > 0 AND length(name) <= 128),
			value     TEXT NOT NULL CHECK(length(value) > 0 AND length(value) <= 512),
			count     INTEGER NOT NULL DEFAULT 1,
			last_used INTEGER NOT NULL DEFAULT 0,
			source    TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (name, value)
		);
		CREATE INDEX IF NOT EXISTS idx_autofill_name ON autofill(name, count DESC, last_used DESC);
		CREATE TABLE IF NOT EXISTS bookmarks (
			url     TEXT PRIMARY KEY,
			title   TEXT NOT NULL,
			created INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS idb_stores (
			origin     TEXT NOT NULL,
			db_name    TEXT NOT NULL,
			store_name TEXT NOT NULL,
			key_path   TEXT NOT NULL DEFAULT '',
			version    INTEGER NOT NULL DEFAULT 1,
			PRIMARY KEY (origin, db_name, store_name)
		);
		CREATE TABLE IF NOT EXISTS idb_records (
			origin     TEXT NOT NULL,
			db_name    TEXT NOT NULL,
			store_name TEXT NOT NULL,
			rec_key    TEXT NOT NULL,
			value_json TEXT NOT NULL,
			PRIMARY KEY (origin, db_name, store_name, rec_key)
		);
		CREATE TABLE IF NOT EXISTS downloads (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			url        TEXT NOT NULL,
			filename   TEXT NOT NULL,
			save_path  TEXT NOT NULL,
			bytes      INTEGER NOT NULL DEFAULT 0,
			status     TEXT NOT NULL DEFAULT 'complete',
			created_at INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS secrets (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			origin     TEXT NOT NULL CHECK(length(origin) > 0 AND length(origin) <= 256),
			username   TEXT NOT NULL CHECK(length(username) > 0 AND length(username) <= 256),
			nonce      BLOB NOT NULL CHECK(length(nonce) = 12),
			ciphertext BLOB NOT NULL CHECK(length(ciphertext) > 16),
			key_salt   BLOB NOT NULL CHECK(length(key_salt) = 16),
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			UNIQUE(origin, username)
		);
	`)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	return nil
}

// Path is the database file path.
func (s *Store) Path() string { return s.path }

// DB is the underlying connection so other profile tables (the HTTP cache)
// can share this file.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Get returns a setting. ok is false when the key is absent.
func (s *Store) Get(ctx context.Context, key string) (string, bool, error) {
	if key == "" {
		return "", false, errors.New("store: empty key")
	}
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get %q: %w", key, err)
	}
	return v, true, nil
}

// Set writes a setting.
func (s *Store) Set(ctx context.Context, key, value string) error {
	if key == "" {
		return errors.New("store: empty key")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	if err != nil {
		return fmt.Errorf("store: set %q: %w", key, err)
	}
	return nil
}

// Delete removes a setting. Missing keys are not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("store: empty key")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	if err != nil {
		return fmt.Errorf("store: delete %q: %w", key, err)
	}
	return nil
}

// Keys lists setting names in sorted order.
func (s *Store) Keys(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key FROM settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// PutFile stores a named blob (downloads, generated assets, user files).
func (s *Store) PutFile(ctx context.Context, name string, data []byte) error {
	if name == "" {
		return errors.New("store: empty file name")
	}
	if data == nil {
		data = []byte{}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO files(name, data, updated) VALUES(?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET data = excluded.data, updated = excluded.updated
	`, name, data, time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("store: put file %q: %w", name, err)
	}
	return nil
}

// GetFile returns a stored blob. ok is false when the name is absent.
func (s *Store) GetFile(ctx context.Context, name string) ([]byte, bool, error) {
	if name == "" {
		return nil, false, errors.New("store: empty file name")
	}
	var b []byte
	err := s.db.QueryRowContext(ctx, `SELECT data FROM files WHERE name = ?`, name).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get file %q: %w", name, err)
	}
	return b, true, nil
}

// DeleteFile removes a stored blob. Missing names are not an error.
func (s *Store) DeleteFile(ctx context.Context, name string) error {
	if name == "" {
		return errors.New("store: empty file name")
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM files WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("store: delete file %q: %w", name, err)
	}
	return nil
}

// ListFiles returns stored file names in sorted order.
func (s *Store) ListFiles(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM files ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// StorageGet returns an origin-scoped localStorage item.
func (s *Store) StorageGet(ctx context.Context, origin, key string) (string, bool, error) {
	if s == nil || origin == "" || key == "" {
		return "", false, nil
	}
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM local_storage WHERE origin = ? AND key = ?`, origin, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// StorageSet writes an origin-scoped localStorage item.
func (s *Store) StorageSet(ctx context.Context, origin, key, value string) error {
	if s == nil || origin == "" || key == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO local_storage(origin, key, value) VALUES(?, ?, ?)
		ON CONFLICT(origin, key) DO UPDATE SET value = excluded.value
	`, origin, key, value)
	return err
}

// StorageDelete removes an origin-scoped localStorage item.
func (s *Store) StorageDelete(ctx context.Context, origin, key string) error {
	if s == nil || origin == "" || key == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM local_storage WHERE origin = ? AND key = ?`, origin, key)
	return err
}

// StorageClear removes all localStorage items for origin.
func (s *Store) StorageClear(ctx context.Context, origin string) error {
	if s == nil || origin == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM local_storage WHERE origin = ?`, origin)
	return err
}

// StorageList returns all localStorage key-value pairs for origin.
func (s *Store) StorageList(ctx context.Context, origin string) (map[string]string, error) {
	out := map[string]string{}
	if s == nil || origin == "" {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM local_storage WHERE origin = ? ORDER BY key`, origin)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

