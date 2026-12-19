package store

import (
	"context"
	"time"
)

// DownloadEntry represents a completed or failed browser download stored in SQLite.
type DownloadEntry struct {
	ID        int64  `json:"id"`
	URL       string `json:"url"`
	Filename  string `json:"filename"`
	SavePath  string `json:"save_path"`
	Bytes     int64  `json:"bytes"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

// RecordDownload inserts a download record into SQLite.
func (s *Store) RecordDownload(ctx context.Context, d DownloadEntry) (int64, error) {
	if d.CreatedAt == 0 {
		d.CreatedAt = time.Now().Unix()
	}
	if d.Status == "" {
		d.Status = "complete"
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO downloads (url, filename, save_path, bytes, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		d.URL, d.Filename, d.SavePath, d.Bytes, d.Status, d.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListDownloads returns the most recent downloads (newest first).
func (s *Store) ListDownloads(ctx context.Context, limit int) ([]DownloadEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, url, filename, save_path, bytes, status, created_at FROM downloads ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DownloadEntry
	for rows.Next() {
		var d DownloadEntry
		if err := rows.Scan(&d.ID, &d.URL, &d.Filename, &d.SavePath, &d.Bytes, &d.Status, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
