package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/authengine"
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
	if out := run("--create", "--password", "first-password-123"); !strings.Contains(out, "two-factor authentication is OFF") {
		t.Fatalf("output does not say two-factor is off: %s", out)
	}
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
	if out := run("--password", "second-password-123"); !strings.Contains(out, "two-factor authentication is ON") {
		t.Fatalf("output does not say two-factor is on: %s", out)
	}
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

func TestRecoverAdminForcesANewPassword(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/t.db"
	open := func(ctx context.Context) (*store.DB, error) { return store.Open(ctx, path) }
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name string
		args []string
		due  bool
	}{
		{"created", []string{"--create"}, true},
		{"generated", nil, true},
		{"typed password kept for scripts", []string{"--password", "typed-password-123", "--no-password-change"}, false},
		{"typed password", []string{"--password", "typed-password-456"}, true},
		{"with 2fa reset", []string{"--reset-2fa"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := runRecoverAdmin(ctx, logger, tc.args, &out, open); err != nil {
				t.Fatal(err)
			}
			db, err := open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			u, err := db.GetUserByEmail(ctx, defaultRecoverAdminUsername)
			if err != nil {
				t.Fatal(err)
			}
			if u.PasswordChangeDue != tc.due || strings.Contains(out.String(), "this password is temporary") != tc.due {
				t.Errorf("due = %v, output %s", u.PasswordChangeDue, out.String())
			}
		})
	}
	if _, err := parseRecoverAdminArgs([]string{"--no-password-change"}); err == nil {
		t.Error("a generated password could be made permanent")
	}
}

type recoverHarness struct {
	t    *testing.T
	db   *store.DB
	open func(context.Context) (*store.DB, error)
	user *store.User
}

// newRecoverHarness has one existing root account, admin.
func newRecoverHarness(t *testing.T) *recoverHarness {
	t.Helper()
	path := t.TempDir() + "/t.db"
	h := &recoverHarness{t: t, open: func(ctx context.Context) (*store.DB, error) { return store.Open(ctx, path) }}
	h.run("--create", "--password", "first-password-123")
	db, err := h.open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h.db = db
	if h.user, err = db.GetUserByEmail(context.Background(), defaultRecoverAdminUsername); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *recoverHarness) try(args ...string) (string, error) {
	var out bytes.Buffer
	err := runRecoverAdmin(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)), args, &out, h.open)
	return out.String(), err
}

func (h *recoverHarness) run(args ...string) string {
	h.t.Helper()
	out, err := h.try(args...)
	if err != nil {
		h.t.Fatalf("recover-admin %v: %v", args, err)
	}
	return out
}

func (h *recoverHarness) exec(q string, args ...any) {
	h.t.Helper()
	if _, err := h.db.ExecContext(context.Background(), q, args...); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
}

func (h *recoverHarness) count(q string) (n int) {
	h.t.Helper()
	if err := h.db.QueryRowContext(context.Background(), q).Scan(&n); err != nil {
		h.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// lateSession opens a live session for the only library user, from inside a trigger.
const lateSession = `INSERT INTO theauth_sessions (id, user_id, token_hash, created_at, expires_at)
	SELECT 'late', engine_id, x'aa', 1, 9999999999999999 FROM authengine_user_map LIMIT 1`

// The clean-up may not depend on the password being temporary.
func TestRecoverAdminRetiresCodesAndLinks(t *testing.T) {
	for name, args := range map[string][]string{
		"temporary": {"--password", "second-password-123"},
		"permanent": {"--password", "second-password-123", "--no-password-change"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRecoverHarness(t)
			now := time.Now().UTC()
			at, later := now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano)
			id, soon := h.user.ID, now.Add(time.Hour).Unix()
			const lib = `(SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`
			h.exec(`INSERT INTO login_links (id, token_hash, user_id, minted_by, created_at, expires_at) VALUES ('l1', 'h1', ?, ?, ?, ?)`, id, id, at, later)
			h.exec(`INSERT INTO mobile_pairing_codes (id, lookup, code_hash, owner_user_id, created_at, expires_at) VALUES ('p1', ?, 'h', ?, ?, ?), ('p2', 'phone', 'h', ?, ?, ?)`,
				store.CLIPairingLookupPrefix+"x", id, at, later, id, at, later)
			h.exec(`INSERT INTO theauth_device_codes (id, device_code_hash, user_code, status, approver_id, created_at, expires_at) VALUES ('d1', x'01', 'AAAA', 'approved', `+lib+`, 1, 9999999999999999)`, id)
			h.exec(`INSERT INTO agent_sign_in_requests (id, device_code_hash, user_code_hash, channel, name, client_kind, status, poll_interval, decided_by, created_at, expires_at)
				VALUES ('a1', 'h1', 'u1', 'device', 'coder', 'codex', ?, 5, ?, ?, ?)`, store.AgentSignInApproved, id, now.Unix(), soon)
			h.exec(`INSERT INTO mcp_oauth_requests (id, client_id, redirect_uri, code_challenge, scopes, resource, created_at, expires_at, user_id, approved, code_hash, code_expires_at)
				VALUES ('m1', 'c', 'r', 'cc', 's', 'res', ?, ?, ?, 1, 'h1', ?)`, now.Unix(), soon, id, soon)
			h.exec(`INSERT INTO theauth_password_reset_tokens (id, user_id, token_hash, expires_at, created_at) VALUES ('r1', `+lib+`, x'01', 9999999999999999, 1)`, id)
			h.exec(`INSERT INTO theauth_session_links (id, user_id, token_hash, created_at, expires_at) VALUES ('s1', `+lib+`, x'01', 1, 9999999999999999)`, id)
			h.exec(`INSERT INTO calendar_feeds (user_id, token_hash, token_id, created_at) VALUES (?, 'h1', '', ?)`, id, at)
			// A link used while the recovery runs opens a session after the first clean-up.
			h.exec(`CREATE TRIGGER t_late AFTER UPDATE OF revoked_at ON login_links BEGIN ` + lateSession + `; END`)

			h.run(args...)

			if n := h.count(`SELECT COUNT(*) FROM theauth_sessions WHERE token_hash = x'aa'`); n != 1 {
				t.Fatalf("the late session was not opened: %d", n)
			}
			for what, q := range map[string]string{ //nolint:gosec // test SQL count queries, no credentials
				"login link":          `SELECT COUNT(*) FROM login_links WHERE revoked_at IS NULL`,
				"pairing code":        `SELECT COUNT(*) FROM mobile_pairing_codes WHERE used_at IS NULL`,
				"device login":        `SELECT COUNT(*) FROM theauth_device_codes WHERE status = 'approved'`,
				"agent sign-in":       `SELECT COUNT(*) FROM agent_sign_in_requests WHERE status = 'approved'`,
				"mcp code":            `SELECT COUNT(*) FROM mcp_oauth_requests WHERE code_used_at IS NULL AND code_expires_at > unixepoch()`,
				"session link":        `SELECT COUNT(*) FROM theauth_session_links`,
				"calendar feed":       `SELECT COUNT(*) FROM calendar_feeds`,
				"session":             `SELECT COUNT(*) FROM theauth_sessions WHERE revoked_at IS NULL`,
				"password reset link": `SELECT COUNT(*) FROM theauth_password_reset_tokens`,
			} {
				if n := h.count(q); n != 0 {
					t.Errorf("%s: %d still live", what, n)
				}
			}
		})
	}
}

// What signs in without the password is counted and kept, so CI survives, unless the operator asks.
func TestRecoverAdminAccessReview(t *testing.T) {
	ctx := context.Background()
	h := newRecoverHarness(t)
	id := h.user.ID
	const other = "user_other"
	if err := h.db.CreateUser(ctx, store.User{ID: other, Email: "other@example.test", DisplayName: "other", Abilities: []string{api.AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	eng, err := authengine.New(h.db.DB, authengine.Config{BaseURL: "http://localhost", Directory: authengine.NewDirectory(h.db.DB)})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	past := time.Now().Add(-time.Hour)
	if _, _, err := eng.MintToken(ctx, authengine.MintInput{OwnerLegacyID: id, Name: "ci", Abilities: []string{api.AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []store.APIToken{
		{ID: "tok_old", Name: "old", TokenHash: "h1", Abilities: []string{api.AbilityRead}, CreatedAt: past, OwnerUserID: id},
		{ID: "tok_expired", Name: "expired", TokenHash: "h2", Abilities: []string{api.AbilityRead}, CreatedAt: past, ExpiresAt: &past, OwnerUserID: id},
		{ID: "tok_other", Name: "other", TokenHash: "h3", Abilities: []string{api.AbilityRead}, CreatedAt: past, OwnerUserID: other},
	} {
		if err := h.db.SaveAPIToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	later := now.Add(time.Hour).UTC().Format(time.RFC3339Nano)
	const lib = `(SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`
	h.exec(`INSERT INTO agents (id, owner_user_id, name, client_kind, status, abilities, created_at, expires_at)
		VALUES ('ag1', ?, 'coder', 'codex', 'active', '[]', ?, ?), ('ag2', ?, 'coder', 'codex', 'active', '[]', ?, ?)`, id, later, later, other, later, later)
	h.exec(`INSERT INTO mcp_oauth_grants (id, client_id, user_id, scopes, resource, created_at, expires_at) VALUES ('g1', 'c', ?, 's', 'r', 1, ?)`, id, now.Add(time.Hour).Unix())
	h.exec(`INSERT INTO theauth_webauthn_credentials (id, user_id, credential_id, public_key, aaguid, created_at) VALUES ('w1', `+lib+`, x'01', x'01', x'00', 1)`, id)
	h.exec(`INSERT INTO user_oauth_identities (id, user_id, provider, provider_user_id, created_at) VALUES ('i1', ?, 'github', '1', ?), ('i2', ?, 'github', '2', ?)`, id, later, other, later)

	const summary = "2 API tokens, 1 agents, 1 connected apps, 1 passkeys, 1 linked sign-ins"
	for range 2 {
		if out := h.run("--password", "second-password-123"); !strings.Contains(out, "access KEPT for this account: "+summary) {
			t.Fatalf("default run must count and keep: %s", out)
		}
	}
	// A passkey used just before it is removed must not leave a token or session behind.
	h.exec(`CREATE TRIGGER t_late AFTER DELETE ON theauth_webauthn_credentials BEGIN ` + lateSession + `;
		INSERT INTO api_tokens (id, name, token_hash, abilities, created_at, owner_user_id)
			SELECT 'tok_late', 'late', 'h9', '["root"]', '2026-01-01T00:00:00Z', legacy_id FROM authengine_user_map
			WHERE engine_id = OLD.user_id; END`)
	if out := h.run("--password", "third-password-123", "--revoke-access"); !strings.Contains(out, "access REVOKED for this account: "+summary) {
		t.Fatalf("revoke output: %s", out)
	}
	if n := h.count(`SELECT COUNT(*) FROM theauth_sessions WHERE revoked_at IS NULL`); n != 0 {
		t.Errorf("sessions left: %d", n)
	}
	if n := h.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'account.access_revoked_by_host'
		AND json_extract(detail, '$.api_tokens') = 2 AND json_extract(detail, '$.passkeys') = 1`); n != 1 {
		t.Errorf("audit rows with counts: %d", n)
	}
	if out := h.run("--password", "fourth-password-123"); !strings.Contains(out, "0 API tokens, 0 agents, 0 connected apps, 0 passkeys, 0 linked sign-ins") {
		t.Fatalf("something survived: %s", out)
	}
	if h.count(`SELECT COUNT(*) FROM api_tokens WHERE id = 'tok_late'`) != 1 {
		t.Error("the late token was not minted, so the order was not checked")
	}
	for what, q := range map[string]string{ //nolint:gosec // test SQL count queries, no credentials
		"token":           `SELECT COUNT(*) FROM api_tokens WHERE id = 'tok_other' AND revoked_at IS NULL`,
		"agent":           `SELECT COUNT(*) FROM agents WHERE id = 'ag2' AND status = 'active'`,
		"linked identity": `SELECT COUNT(*) FROM user_oauth_identities WHERE id = 'i2'`,
	} {
		if h.count(q) != 1 {
			t.Errorf("another account's %s was revoked", what)
		}
	}
}

func TestRecoverAdminIsAlwaysAudited(t *testing.T) {
	h := newRecoverHarness(t)
	h.run("--password", "second-password-123", "--no-password-change")
	h.run("--password", "third-password-123", "--reset-2fa")
	rows, err := h.db.QueryContext(context.Background(), `SELECT detail, actor_type, path FROM audit_log WHERE action = 'account.password_reset_by_host' ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	want := []map[string]bool{
		{"created": true, "temporary": true, "two_factor_reset": false, "revoke_access_requested": false},
		{"created": false, "temporary": false, "two_factor_reset": false, "revoke_access_requested": false},
		{"created": false, "temporary": true, "two_factor_reset": true, "revoke_access_requested": false},
	}
	i := 0
	for ; rows.Next(); i++ {
		var detail, actor, path string
		if err := rows.Scan(&detail, &actor, &path); err != nil {
			t.Fatal(err)
		}
		var got map[string]bool
		if err := json.Unmarshal([]byte(detail), &got); err != nil || i >= len(want) {
			t.Fatalf("row %d: %s, %v", i, detail, err)
		}
		for k, v := range want[i] {
			if got[k] != v {
				t.Errorf("row %d %s = %v, want %v", i, k, got[k], v)
			}
		}
		if actor != "host" || !strings.Contains(path, h.user.ID) || strings.Contains(detail+path, "password-123") {
			t.Errorf("row %d: actor %q, path %q", i, actor, path)
		}
	}
	if err := rows.Err(); err != nil || i != len(want) {
		t.Fatalf("audit rows = %d, want %d, %v", i, len(want), err)
	}
}

// The library refuses these too, but only after the old password is gone.
func TestRecoverAdminRefusesABadPasswordBeforeAnyWrite(t *testing.T) {
	h := newRecoverHarness(t)
	for name, password := range map[string]string{"too short": "short", "too long": strings.Repeat("a", 73)} {
		t.Run(name, func(t *testing.T) {
			if _, err := h.try("--password", password); err == nil || strings.Contains(err.Error(), password) {
				t.Fatalf("error = %v", err)
			}
			u, err := h.db.GetUserByEmail(context.Background(), defaultRecoverAdminUsername)
			if err != nil {
				t.Fatal(err)
			}
			if bcrypt.CompareHashAndPassword([]byte(*u.PasswordHash), []byte("first-password-123")) != nil {
				t.Fatal("the old password was replaced")
			}
		})
	}
	if n := h.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'account.password_reset_by_host'`); n != 1 {
		t.Errorf("audit rows = %d, want only the first run", n)
	}
}
