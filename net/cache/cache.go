// Package cache is Chromium's net/http disk cache for one profile:
// responses keyed by URL, with validators and an expiry, in SQLite.
package cache

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// DefaultMaxBytes is the cache budget when the profile does not set one.
// gofar defaults to 4 GiB; a developer profile stays smaller.
const DefaultMaxBytes = 64 << 20

// Entry is one stored response.
type Entry struct {
	URL            string
	Status         int
	Header         http.Header
	Body           []byte
	ETag           string
	LastModified   string
	FreshUntil     time.Time
	MustRevalidate bool
	Vary           map[string]string
}

// Cache is the http_cache table in a profile database.
type Cache struct {
	db       *sql.DB
	MaxBytes int64
}

// Open creates the cache table in db (typically store.Store.DB).
func Open(db *sql.DB) (*Cache, error) {
	if db == nil {
		return nil, errors.New("cache: nil db")
	}
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS http_cache (
			url              TEXT PRIMARY KEY,
			status           INTEGER NOT NULL,
			headers          TEXT NOT NULL,
			body             BLOB NOT NULL,
			etag             TEXT,
			last_modified    TEXT,
			fresh_until      INTEGER NOT NULL,
			must_revalidate  INTEGER NOT NULL,
			vary             TEXT,
			stored_at        INTEGER NOT NULL,
			accessed_at      INTEGER NOT NULL
		);
	`)
	if err != nil {
		return nil, fmt.Errorf("cache: migrate: %w", err)
	}
	return &Cache{db: db, MaxBytes: DefaultMaxBytes}, nil
}

// Lookup returns the entry for key. ok is false on a miss.
func (c *Cache) Lookup(ctx context.Context, key string) (*Entry, bool, error) {
	var (
		status, fresh, must     int64
		headers, etag, lm, vary sql.NullString
		body                    []byte
	)
	err := c.db.QueryRowContext(ctx, `
		SELECT status, headers, body, etag, last_modified, fresh_until, must_revalidate, vary
		FROM http_cache WHERE url = ?
	`, key).Scan(&status, &headers, &body, &etag, &lm, &fresh, &must, &vary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	e := &Entry{
		URL:            key,
		Status:         int(status),
		Header:         http.Header{},
		Body:           body,
		ETag:           etag.String,
		LastModified:   lm.String,
		FreshUntil:     time.UnixMilli(fresh),
		MustRevalidate: must != 0,
	}
	if headers.Valid && headers.String != "" {
		_ = json.Unmarshal([]byte(headers.String), &e.Header)
	}
	if vary.Valid && vary.String != "" {
		_ = json.Unmarshal([]byte(vary.String), &e.Vary)
	}
	return e, true, nil
}

// Touch updates LRU time for a fresh hit.
func (c *Cache) Touch(ctx context.Context, key string, now time.Time) error {
	_, err := c.db.ExecContext(ctx, `UPDATE http_cache SET accessed_at = ? WHERE url = ?`, now.UnixMilli(), key)
	return err
}

// Store inserts or replaces an entry and evicts least-recently-used rows
// past MaxBytes.
func (c *Cache) Store(ctx context.Context, e *Entry, now time.Time) error {
	if e == nil || e.URL == "" {
		return errors.New("cache: empty entry")
	}
	hb, err := json.Marshal(e.Header)
	if err != nil {
		return err
	}
	var vb []byte
	if len(e.Vary) > 0 {
		vb, err = json.Marshal(e.Vary)
		if err != nil {
			return err
		}
	}
	must := 0
	if e.MustRevalidate {
		must = 1
	}
	_, err = c.db.ExecContext(ctx, `
		INSERT INTO http_cache(url, status, headers, body, etag, last_modified, fresh_until, must_revalidate, vary, stored_at, accessed_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET
			status = excluded.status,
			headers = excluded.headers,
			body = excluded.body,
			etag = excluded.etag,
			last_modified = excluded.last_modified,
			fresh_until = excluded.fresh_until,
			must_revalidate = excluded.must_revalidate,
			vary = excluded.vary,
			stored_at = excluded.stored_at,
			accessed_at = excluded.accessed_at
	`, e.URL, e.Status, string(hb), e.Body, e.ETag, e.LastModified, e.FreshUntil.UnixMilli(), must, string(vb), now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	return c.evict(ctx)
}

// UpdateMeta refreshes validators and freshness after a 304, keeping the body.
func (c *Cache) UpdateMeta(ctx context.Context, e *Entry, now time.Time) error {
	hb, err := json.Marshal(e.Header)
	if err != nil {
		return err
	}
	var vb []byte
	if len(e.Vary) > 0 {
		vb, _ = json.Marshal(e.Vary)
	}
	must := 0
	if e.MustRevalidate {
		must = 1
	}
	_, err = c.db.ExecContext(ctx, `
		UPDATE http_cache
		SET status = ?, headers = ?, etag = ?, last_modified = ?, fresh_until = ?, must_revalidate = ?, vary = ?, accessed_at = ?
		WHERE url = ?
	`, e.Status, string(hb), e.ETag, e.LastModified, e.FreshUntil.UnixMilli(), must, string(vb), now.UnixMilli(), e.URL)
	return err
}

// Delete removes one entry.
func (c *Cache) Delete(ctx context.Context, key string) error {
	_, err := c.db.ExecContext(ctx, `DELETE FROM http_cache WHERE url = ?`, key)
	return err
}

func (c *Cache) evict(ctx context.Context) error {
	if c.MaxBytes <= 0 {
		return nil
	}
	var total sql.NullInt64
	if err := c.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(LENGTH(body)), 0) FROM http_cache`).Scan(&total); err != nil {
		return err
	}
	if total.Int64 <= c.MaxBytes {
		return nil
	}
	target := c.MaxBytes * 95 / 100
	rows, err := c.db.QueryContext(ctx, `SELECT url, LENGTH(body) FROM http_cache ORDER BY accessed_at ASC`)
	if err != nil {
		return err
	}
	type victim struct {
		url string
		n   int64
	}
	var drop []victim
	left := total.Int64
	for rows.Next() && left > target {
		var v victim
		if err := rows.Scan(&v.url, &v.n); err != nil {
			rows.Close()
			return err
		}
		drop = append(drop, v)
		left -= v.n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range drop {
		if _, err := c.db.ExecContext(ctx, `DELETE FROM http_cache WHERE url = ?`, v.url); err != nil {
			return err
		}
	}
	return nil
}
