package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// SecretMeta is non-sensitive credential metadata (never contains plaintext password).
type SecretMeta struct {
	ID        int64  `json:"id"`
	Origin    string `json:"origin"`
	Username  string `json:"username"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// SecretCredential is a decrypted origin-scoped credential.
type SecretCredential struct {
	SecretMeta
	Password string `json:"-"`
}

var (
	secretsKeyMu sync.Mutex
	secretsKeys  = map[*Store][]byte{}
)

// SetSecretsMasterKey overrides the 32-byte AES-256 master key for this Store
// (useful for tests or custom key providers).
func (s *Store) SetSecretsMasterKey(key []byte) error {
	if len(key) != 32 {
		return errors.New("store: master key must be 32 bytes")
	}
	cp := make([]byte, 32)
	copy(cp, key)
	secretsKeyMu.Lock()
	secretsKeys[s] = cp
	secretsKeyMu.Unlock()
	return nil
}

// NormalizeSecretOrigin canonicalizes a URL or host into "scheme://host" (lowercase).
func NormalizeSecretOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("store: empty origin")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("store: invalid origin %q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("store: unsupported origin scheme %q", scheme)
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

func (s *Store) masterKey() ([]byte, error) {
	secretsKeyMu.Lock()
	if k := secretsKeys[s]; len(k) == 32 {
		secretsKeyMu.Unlock()
		return k, nil
	}
	secretsKeyMu.Unlock()

	key, err := loadOrCreateMasterKey(s.path)
	if err != nil {
		return nil, err
	}
	secretsKeyMu.Lock()
	secretsKeys[s] = key
	secretsKeyMu.Unlock()
	return key, nil
}

func loadOrCreateMasterKey(dbPath string) ([]byte, error) {
	// 1. On macOS with a real profile DB, prefer macOS Keychain for the master key.
	if runtime.GOOS == "darwin" && dbPath != "" && !strings.HasPrefix(dbPath, os.TempDir()) {
		if k, ok := loadKeychainMasterKey(); ok {
			return k, nil
		}
		k := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, k); err != nil {
			return nil, err
		}
		if saveKeychainMasterKey(k) {
			return k, nil
		}
	}
	// 2. Fallback: 0600 keyfile alongside chromiumgo.db.
	keyPath := filepath.Join(filepath.Dir(dbPath), "vault.key")
	if b, err := os.ReadFile(keyPath); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) == 32 {
			_ = os.Chmod(keyPath, 0o600)
			return k, nil
		}
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

const keychainService = "ChromiumGo.SecretsMasterKey"
const keychainAccount = "default"

func loadKeychainMasterKey() ([]byte, bool) {
	out, err := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", keychainAccount, "-w").Output()
	if err != nil {
		return nil, false
	}
	k, err := hex.DecodeString(strings.TrimSpace(string(out)))
	if err != nil || len(k) != 32 {
		return nil, false
	}
	return k, true
}

func saveKeychainMasterKey(k []byte) bool {
	err := exec.Command("security", "add-generic-password", "-U", "-s", keychainService, "-a", keychainAccount, "-w", hex.EncodeToString(k)).Run()
	return err == nil
}

func deriveRecordKey(masterKey, salt []byte) ([]byte, error) {
	return hkdf.Key(sha256.New, masterKey, salt, "chromiumgo-secrets-v1", 32)
}

func secretAAD(origin, username string) []byte {
	return []byte(origin + "\x00" + username)
}

// SaveSecret encrypts password with AES-256-GCM (per-record HKDF salt + 96-bit nonce + AAD)
// and stores it in SQLite keyed by (origin, username).
func (s *Store) SaveSecret(ctx context.Context, rawOrigin, username, password string) error {
	origin, err := NormalizeSecretOrigin(rawOrigin)
	if err != nil {
		return err
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("store: empty username")
	}
	if password == "" {
		return errors.New("store: empty password")
	}
	mk, err := s.masterKey()
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return err
	}
	recKey, err := deriveRecordKey(mk, salt)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(recKey)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	ct := gcm.Seal(nil, nonce, []byte(password), secretAAD(origin, username))
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO secrets (origin, username, nonce, ciphertext, key_salt, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(origin, username) DO UPDATE SET
			nonce = excluded.nonce,
			ciphertext = excluded.ciphertext,
			key_salt = excluded.key_salt,
			updated_at = excluded.updated_at
	`, origin, username, nonce, ct, salt, now, now)
	return err
}

// ListSecrets returns all stored credential metadata (never plaintext passwords).
func (s *Store) ListSecrets(ctx context.Context) ([]SecretMeta, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, origin, username, created_at, updated_at FROM secrets ORDER BY origin, updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SecretMeta
	for rows.Next() {
		var m SecretMeta
		if err := rows.Scan(&m.ID, &m.Origin, &m.Username, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetSecretsForOrigin decrypts and returns all credentials matching rawOrigin (most recently updated first).
func (s *Store) GetSecretsForOrigin(ctx context.Context, rawOrigin string) ([]SecretCredential, error) {
	origin, err := NormalizeSecretOrigin(rawOrigin)
	if err != nil {
		return nil, err
	}
	mk, err := s.masterKey()
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, origin, username, nonce, ciphertext, key_salt, created_at, updated_at
		 FROM secrets WHERE origin = ? ORDER BY updated_at DESC`, origin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SecretCredential
	for rows.Next() {
		var cred SecretCredential
		var nonce, ct, salt []byte
		if err := rows.Scan(&cred.ID, &cred.Origin, &cred.Username, &nonce, &ct, &salt, &cred.CreatedAt, &cred.UpdatedAt); err != nil {
			return nil, err
		}
		recKey, err := deriveRecordKey(mk, salt)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(recKey)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		pt, err := gcm.Open(nil, nonce, ct, secretAAD(cred.Origin, cred.Username))
		if err != nil {
			return nil, fmt.Errorf("store: decrypt secret for %s: %w", cred.Origin, err)
		}
		cred.Password = string(pt)
		out = append(out, cred)
	}
	return out, rows.Err()
}

// DeleteSecret removes a stored credential for (origin, username).
func (s *Store) DeleteSecret(ctx context.Context, rawOrigin, username string) error {
	origin, err := NormalizeSecretOrigin(rawOrigin)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`DELETE FROM secrets WHERE origin = ? AND username = ?`, origin, strings.TrimSpace(username))
	return err
}
