package store

import (
	"context"
	"fmt"
	"strings"
)

// AutofillEntry is a single non-secret form autofill suggestion (field name + value).
type AutofillEntry struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Count    int    `json:"count"`
	LastUsed int64  `json:"last_used"`
	Source   string `json:"source,omitempty"`
}

// UpsertAutofill stores or updates an autofill entry in the profile store.
func (s *Store) UpsertAutofill(ctx context.Context, e AutofillEntry) error {
	name := strings.ToLower(strings.TrimSpace(e.Name))
	val := strings.TrimSpace(e.Value)
	if name == "" || val == "" {
		return nil
	}
	if e.Count <= 0 {
		e.Count = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO autofill(name, value, count, last_used, source) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(name, value) DO UPDATE SET
			count = MAX(autofill.count, excluded.count),
			last_used = MAX(autofill.last_used, excluded.last_used),
			source = CASE WHEN excluded.source != '' THEN excluded.source ELSE autofill.source END
	`, name, val, e.Count, e.LastUsed, e.Source)
	if err != nil {
		return fmt.Errorf("store: upsert autofill %q: %w", name, err)
	}
	return nil
}

// AutofillSuggest returns up to limit autofill suggestions for fieldName matching prefix.
func (s *Store) AutofillSuggest(ctx context.Context, fieldName, prefix string, limit int) ([]AutofillEntry, error) {
	if limit <= 0 {
		limit = 10
	}
	name := strings.ToLower(strings.TrimSpace(fieldName))
	prefix = strings.TrimSpace(prefix)
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, value, count, last_used, source
		FROM autofill
		WHERE name = ? AND (? = '' OR lower(value) LIKE lower(?) || '%')
		ORDER BY count DESC, last_used DESC
		LIMIT ?
	`, name, prefix, prefix, limit)
	if err != nil {
		return nil, fmt.Errorf("store: autofill suggest: %w", err)
	}
	defer rows.Close()
	var out []AutofillEntry
	for rows.Next() {
		var e AutofillEntry
		if err := rows.Scan(&e.Name, &e.Value, &e.Count, &e.LastUsed, &e.Source); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// AutofillCount returns the total number of stored autofill entries.
func (s *Store) AutofillCount(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM autofill`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
