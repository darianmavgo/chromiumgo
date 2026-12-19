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

var sensitiveFieldTokens = []string{
	"pass", "pwd", "cvv", "cvc", "csc", "card", "cc-", "cc_",
	"iban", "routing", "ssn", "social", "pin", "otp", "totp",
	"mfa", "2fa", "token", "csrf", "xsrf", "secret", "apikey", "api_key",
}

// IsSensitiveAutofill reports whether a field name or value looks like a secret
// or payment credential that must never be stored in the autofill table.
func IsSensitiveAutofill(name, value string) bool {
	ln := strings.ToLower(strings.TrimSpace(name))
	for _, tok := range sensitiveFieldTokens {
		if strings.Contains(ln, tok) {
			return true
		}
	}
	if looksLikePaymentCard(value) {
		return true
	}
	return false
}

// looksLikePaymentCard returns true if s consists of 13-19 digits (with optional
// spaces or dashes) that pass the Luhn check.
func looksLikePaymentCard(s string) bool {
	var digits [20]int
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '-' {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
		if n >= 19 {
			return false
		}
		digits[n] = int(c - '0')
		n++
	}
	if n < 13 || n > 19 {
		return false
	}
	sum := 0
	alt := false
	for i := n - 1; i >= 0; i-- {
		d := digits[i]
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// UpsertAutofill stores or updates a non-secret autofill entry in the profile store.
// Sensitive fields (passwords, tokens, CVVs, Luhn card numbers) are silently refused.
func (s *Store) UpsertAutofill(ctx context.Context, e AutofillEntry) error {
	name := strings.ToLower(strings.TrimSpace(e.Name))
	val := strings.TrimSpace(e.Value)
	if name == "" || val == "" || len(name) > 128 || len(val) > 512 {
		return nil
	}
	if IsSensitiveAutofill(name, val) {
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
	escPrefix := escapeLike(prefix)
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, value, count, last_used, source
		FROM autofill
		WHERE name = ? AND (? = '' OR lower(value) LIKE lower(?) || '%' ESCAPE '\')
		ORDER BY count DESC, last_used DESC
		LIMIT ?
	`, name, prefix, escPrefix, limit)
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

// DeleteAutofill removes a single autofill entry (zero-wiped on disk via PRAGMA secure_delete).
func (s *Store) DeleteAutofill(ctx context.Context, name, value string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM autofill WHERE name = ? AND value = ?`,
		strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value))
	return err
}

// ClearAutofill deletes all stored autofill entries (zero-wiped on disk via PRAGMA secure_delete).
func (s *Store) ClearAutofill(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM autofill`)
	return err
}

// AutofillCount returns the total number of stored autofill entries.
func (s *Store) AutofillCount(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM autofill`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
