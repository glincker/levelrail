package store

import (
	"context"
	"testing"
	"time"
)

func countAuditAction(t *testing.T, db *DB, action string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT COUNT(1) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGrantEndsAreAuditedWithTheirReason(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_aud")
	ctx := context.Background()
	_ = db.SetUserRole(ctx, "u_aud", "role_viewer")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_aud", "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GrantTimedRole(ctx, "u_aud", "role_admin", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if got := countAuditAction(t, db, RoleGrantActionSuperseded); got != 1 {
		t.Fatalf("superseded rows = %d, want 1", got)
	}
	// A due grant that no sweep ended is expired, not replaced, when a permanent role lands.
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = 'u_aud' AND ended_at IS NULL`, time.Now().Add(-time.Minute).UTC().Format(roleGrantTime)); err != nil {
		t.Fatal(err)
	}
	if err := db.SetUserRole(ctx, "u_aud", "role_viewer"); err != nil {
		t.Fatal(err)
	}
	if got := countAuditAction(t, db, RoleGrantActionExpired); got != 1 {
		t.Fatalf("expired rows = %d, want 1", got)
	}
	if got := countAuditAction(t, db, RoleGrantActionReplaced); got != 0 {
		t.Fatalf("replaced rows = %d, want 0", got)
	}
}
