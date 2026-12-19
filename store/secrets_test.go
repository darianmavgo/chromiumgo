package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSecretsEncryptedRoundTripAndTamperDetection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "vault.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	key := bytes.Repeat([]byte{0x42}, 32)
	if err := st.SetSecretsMasterKey(key); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	const secretPass = "Sup3rS3cret!TestOnlyPass"
	if err := st.SaveSecret(ctx, "https://github.com/login", "octocat", secretPass); err != nil {
		t.Fatalf("SaveSecret: %v", err)
	}

	// Verify plaintext password is NOT stored anywhere in raw SQLite DB bytes.
	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawDB, []byte(secretPass)) {
		t.Fatal("plaintext password leaked into SQLite database file!")
	}

	// ListSecrets returns metadata only.
	metas, err := st.ListSecrets(ctx)
	if err != nil || len(metas) != 1 || metas[0].Origin != "https://github.com" || metas[0].Username != "octocat" {
		t.Fatalf("unexpected ListSecrets: %+v err=%v", metas, err)
	}

	// Decrypt for matching origin succeeds.
	creds, err := st.GetSecretsForOrigin(ctx, "https://github.com/session")
	if err != nil || len(creds) != 1 || creds[0].Password != secretPass {
		t.Fatalf("GetSecretsForOrigin failed: %+v err=%v", creds, err)
	}

	// Tampering with origin in DB must fail AAD authentication!
	if _, err := st.DB().Exec(`UPDATE secrets SET origin = 'https://evil.example' WHERE username = 'octocat'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSecretsForOrigin(ctx, "https://evil.example"); err == nil {
		t.Fatal("expected AAD authentication failure when origin was tampered")
	}

	// DeleteSecret cleans up cleanly.
	if err := st.DeleteSecret(ctx, "https://evil.example", "octocat"); err != nil {
		t.Fatal(err)
	}
	metas, _ = st.ListSecrets(ctx)
	if len(metas) != 0 {
		t.Fatalf("expected 0 secrets after delete, got %d", len(metas))
	}
}
