package store

import (
	"context"
	"crypto/sha256"
	"path/filepath"
	"testing"
	"time"

	sqlitestore "github.com/glincker/theauth-go/storage/sqlite"
	"github.com/oklog/ulid/v2"
)

// TestMigration3422_SessionsPasskeysTokensSurviveLibraryUpgrade starts from the 1.6.0 schema, writes what a
// signed-in user holds, upgrades, and reads it back through the new library store.
func TestMigration3422_SessionsPasskeysTokensSurviveLibraryUpgrade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3414))
	if err != nil {
		t.Fatalf("open at 3414: %v", err)
	}
	user, sess, cred, tok := ulid.Make(), ulid.Make(), ulid.Make(), ulid.Make()
	sessHash := sha256.Sum256([]byte("session-secret"))
	tokHash := sha256.Sum256([]byte("token-secret"))
	now := time.Now().UnixMilli()
	later := time.Now().Add(time.Hour).UnixMilli()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO theauth_users (id, email, created_at, updated_at) VALUES (?, 'ops@example.com', ?, ?)`, []any{user.String(), now, now}},
		{`INSERT INTO theauth_sessions (id, user_id, token_hash, created_at, expires_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?)`, []any{sess.String(), user.String(), sessHash[:], now, later, now}},
		{`INSERT INTO theauth_webauthn_credentials (id, user_id, credential_id, public_key, aaguid, name, created_at) VALUES (?, ?, ?, ?, ?, 'laptop', ?)`, []any{cred.String(), user.String(), []byte("cred-1"), []byte("pk"), make([]byte, 16), now}},
		{`INSERT INTO theauth_api_tokens (id, owner_id, owner_kind, name, token_hash, created_at) VALUES (?, ?, 'user', 'ci', ?, ?)`, []any{tok.String(), user.String(), tokHash[:], now}},
	} {
		if _, err := old.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	lib, err := sqlitestore.New(cur.DB)
	if err != nil {
		t.Fatal(err)
	}
	s, err := lib.SessionByTokenHash(ctx, sessHash[:])
	if err != nil || s.UserID != user || s.RevokedAt != nil {
		t.Fatalf("session after upgrade = %+v, %v", s, err)
	}
	creds, err := lib.WebAuthnCredentialsByUserID(ctx, user)
	if err != nil || len(creds) != 1 || creds[0].Name != "laptop" {
		t.Fatalf("passkeys after upgrade = %+v, %v", creds, err)
	}
	at, err := lib.APITokenByHash(ctx, tokHash[:])
	if err != nil || at.ID != tok || at.RevokedAt != nil {
		t.Fatalf("token after upgrade = %+v, %v", at, err)
	}
	for _, table := range []string{"theauth_known_devices", "theauth_email_changes", "theauth_sso_domains", "theauth_session_families"} {
		if _, ok := tableRows(ctx, cur, table); !ok {
			t.Errorf("table %s missing after upgrade", table)
		}
	}
}
