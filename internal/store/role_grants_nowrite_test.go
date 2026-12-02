package store

import (
	"context"
	"testing"
	"time"
)

// With nothing due, the revert check must not need the write connection.
func TestRevertExpiredRoleGrantsReadsFirst(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_nw")
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `UPDATE users SET role_id = 'role_viewer' WHERE id = 'u_nw'`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_nw", "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET display_name = display_name WHERE id = 'u_nw'`); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	for _, uid := range []string{"u_nw", ""} {
		if done, err := db.RevertExpiredRoleGrants(short, uid, now); err != nil || len(done) != 0 {
			t.Fatalf("user %q: %v %v while another writer was open", uid, done, err)
		}
	}
}
