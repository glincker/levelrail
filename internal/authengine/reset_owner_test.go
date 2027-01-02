package authengine

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestResetTokenOwnerFailsClosed(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	s := &Sessions{db: db}

	// No tables: the lookup fails, and the reset must stop there, before the library call.
	if _, err := s.ResetTokenOwner(ctx, "x"); err == nil {
		t.Fatal("a failed lookup must be an error, not an unknown token")
	}
	if _, _, err := s.ResetPassword(ctx, "x", "a-new-passphrase-91", ""); err == nil || !strings.Contains(err.Error(), "reset token owner") {
		t.Fatalf("ResetPassword error = %v, want the lookup error", err)
	}

	for _, q := range []string{
		`CREATE TABLE theauth_password_reset_tokens (user_id TEXT, token_hash BLOB)`,
		`CREATE TABLE authengine_user_map (legacy_id TEXT, engine_id TEXT)`,
		`CREATE TABLE users (id TEXT, password_hash TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.ResetTokenOwner(ctx, "x")
	if err != nil || owner != "" {
		t.Fatalf("unknown token = (%q, %v), want empty and nil", owner, err)
	}
}
