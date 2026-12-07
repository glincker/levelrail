package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRecoverAdminReset2FA(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/t.db"
	open := func(ctx context.Context) (*store.DB, error) { return store.Open(ctx, path) }
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	run := func(args ...string) string {
		var out bytes.Buffer
		if err := runRecoverAdmin(ctx, logger, args, &out, open); err != nil {
			t.Fatalf("recover-admin %v: %v", args, err)
		}
		return out.String()
	}
	run("--create", "--password", "first-password-123")
	db, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	count := func(q string) (n int) {
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO theauth_totp_secrets (user_id, secret_enc, confirmed_at, created_at, updated_at)
		SELECT engine_id, x'00', 1, 1, 1 FROM authengine_user_map`); err != nil {
		t.Fatal(err)
	}
	run("--password", "second-password-123")
	if n := count(`SELECT COUNT(*) FROM theauth_totp_secrets`); n != 1 {
		t.Fatalf("without the flag two-factor must stay, got %d secrets", n)
	}
	out := run("--password", "third-password-123", "--reset-2fa")
	if !bytes.Contains([]byte(out), []byte("REMOVED")) {
		t.Fatalf("output does not say two-factor was removed: %s", out)
	}
	if n := count(`SELECT COUNT(*) FROM theauth_totp_secrets`); n != 0 {
		t.Fatalf("secrets left: %d", n)
	}
	if n := count(`SELECT COUNT(*) FROM audit_log WHERE action = 'account.2fa_reset_by_host'`); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}
