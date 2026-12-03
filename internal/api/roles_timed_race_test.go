package api

import (
	"context"
	"sync"
	"testing"
	"time"
)

// Granting while an expiry runs must never record a temporary role as the role to return to.
func TestGrantRacingExpiryKeepsPermanentPrior(t *testing.T) {
	_, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "race@example.com")
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		expireGrantNow(t, db, uid)
		var wg sync.WaitGroup
		for j := 0; j < 4; j++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				now := time.Now()
				_, _ = db.GrantTimedRole(ctx, uid, "role_admin", "race", now.Add(time.Hour), now)
			}()
			go func() {
				defer wg.Done()
				_, _ = db.RevertExpiredRoleGrants(ctx, "", time.Now())
			}()
		}
		wg.Wait()
		var bad int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM role_grants WHERE prior_role_id != 'role_viewer'`).Scan(&bad); err != nil {
			t.Fatal(err)
		}
		if bad != 0 {
			t.Fatalf("round %d: %d grants recorded a temporary role as prior", i, bad)
		}
	}
}
