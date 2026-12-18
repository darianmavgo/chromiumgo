package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Bookmark is a saved URL + title in the user's profile store.
type Bookmark struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Created int64  `json:"created"`
}

// SetBookmark inserts or updates a bookmark.
func (s *Store) SetBookmark(ctx context.Context, rawURL, title string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	if strings.TrimSpace(title) == "" {
		title = rawURL
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO bookmarks(url, title, created) VALUES(?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET title = excluded.title
	`, rawURL, title, time.Now().Unix())
	return err
}

// DeleteBookmark removes a bookmark by URL.
func (s *Store) DeleteBookmark(ctx context.Context, rawURL string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM bookmarks WHERE url = ?`, strings.TrimSpace(rawURL))
	return err
}

// IsBookmarked reports whether rawURL is saved in bookmarks.
func (s *Store) IsBookmarked(ctx context.Context, rawURL string) bool {
	if s == nil || strings.TrimSpace(rawURL) == "" {
		return false
	}
	var u string
	err := s.db.QueryRowContext(ctx, `SELECT url FROM bookmarks WHERE url = ?`, strings.TrimSpace(rawURL)).Scan(&u)
	return err == nil && !errors.Is(err, sql.ErrNoRows)
}

// ListBookmarks returns all saved bookmarks ordered newest-first.
func (s *Store) ListBookmarks(ctx context.Context) ([]Bookmark, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT url, title, created FROM bookmarks ORDER BY created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bookmark
	for rows.Next() {
		var b Bookmark
		if err := rows.Scan(&b.URL, &b.Title, &b.Created); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type savedSession struct {
	URLs   []string `json:"urls"`
	Active int      `json:"active"`
}

// SaveSessionTabs persists the open tab URLs and active tab index for session restore.
func (s *Store) SaveSessionTabs(ctx context.Context, urls []string, active int) error {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(savedSession{URLs: urls, Active: active})
	if err != nil {
		return err
	}
	return s.Set(ctx, "session_tabs", string(b))
}

// LoadSessionTabs restores previously saved tab URLs and active tab index.
func (s *Store) LoadSessionTabs(ctx context.Context) ([]string, int) {
	if s == nil {
		return nil, 0
	}
	raw, ok, err := s.Get(ctx, "session_tabs")
	if err != nil || !ok || raw == "" {
		return nil, 0
	}
	var ss savedSession
	if json.Unmarshal([]byte(raw), &ss) != nil {
		return nil, 0
	}
	return ss.URLs, ss.Active
}
