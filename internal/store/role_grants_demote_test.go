package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// A deliberate demotion during a grant must not be undone when the grant would have expired.
func TestDemotionDuringGrantSurvivesExpiry(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_dm")
	ctx := context.Background()
	if err := db.SetUserRole(ctx, "u_dm", "role_viewer"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_dm", "role_admin", "x", now.Add(time.Minute), now); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateUserAbilities(ctx, "u_dm", []string{"read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RevertExpiredRoleGrants(ctx, "", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	u, err := db.GetUserByID(ctx, "u_dm")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(u.Abilities, []string{"read"}) {
		t.Fatalf("abilities after expiry = %v, want the demoted [read]", u.Abilities)
	}
}

// Roots that only hold the ability through a temporary grant never count as the remaining root.
func TestRootCountsIgnoreActiveGrants(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_perm")
	seedUser(t, db, "u_temp")
	ctx := context.Background()
	if err := db.SetUserRole(ctx, "u_perm", "role_admin"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetUserRole(ctx, "u_temp", "role_viewer"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_temp", "role_admin", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if n, err := db.CountRootUsersExcept(ctx, "u_perm"); err != nil || n != 0 {
		t.Fatalf("CountRootUsersExcept = %d %v, want 0", n, err)
	}
	if n, err := db.CountRootUsersOutsideRole(ctx, "role_viewer"); err != nil || n != 1 {
		t.Fatalf("CountRootUsersOutsideRole = %d %v, want 1 (only the permanent root)", n, err)
	}
}
