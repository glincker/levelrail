package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func expireGrantNow(t *testing.T, db *store.DB, userID string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), userID); err != nil {
		t.Fatal(err)
	}
}

// The first sweep runs at startup, not one interval later, and audits as the system actor.
func TestSweeperRunsAtStartupAndAuditsSystemActor(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "sweepstart@example.com")
	expireGrantNow(t, db, uid)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = rt.RunRoleGrantSweeper(ctx, time.Hour) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rows, _ := db.ListAuditEntries(context.Background(), 10, nil, store.AuditEntryFilter{Action: auditActionRoleGrantExpired})
		if len(rows) == 1 {
			if rows[0].ActorType != auditActorSystem {
				t.Fatalf("actor type = %q, want system", rows[0].ActorType)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no startup sweep audit row: %d", len(rows))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if id, _ := db.UserRoleID(context.Background(), uid); id != "role_viewer" {
		t.Fatalf("role after startup sweep = %q", id)
	}
}

// A user whose grant is due but not yet swept is not counted as root anywhere.
func TestRootListsIgnoreExpiredGrant(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "expiredroot@example.com")
	ctx := context.Background()
	if _, ok := rt.adminIDs(ctx)[uid]; !ok {
		t.Fatal("live temporary root should be listed")
	}
	expireGrantNow(t, db, uid)
	if n, err := db.CountRootUsersExcept(ctx, "nobody"); err != nil {
		t.Fatal(err)
	} else if n != 0 {
		t.Fatalf("root count with expired grant = %d, want 0", n)
	}
	if _, ok := rt.adminIDs(ctx)[uid]; ok {
		t.Fatal("adminIDs kept a user whose grant expired")
	}
	roots, err := rt.rootIDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := roots[uid]; ok {
		t.Fatal("rootIDs kept a user whose grant expired")
	}
}
