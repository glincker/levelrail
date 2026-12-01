package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOneActiveGrantPerUser(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_one")
	ctx := context.Background()
	_ = db.SetUserRole(ctx, "u_one", "role_viewer")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_one", "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO role_grants (id, user_id, role_id, prior_role_id, granted_by, expires_at, created_at) VALUES ('rg_dup','u_one','role_admin','role_viewer','x','2999-01-01T00:00:00.000000000Z','2026-01-01T00:00:00.000000000Z')`); err == nil {
		t.Fatal("a second active grant was accepted")
	}
}

// A custom role that a running grant will return a user to cannot be deleted.
func TestDeleteRoleRefusedWhileGrantReturnsToIt(t *testing.T) {
	db := openTestDB(t)
	seedUser(t, db, "u_del")
	ctx := context.Background()
	if err := db.CreateRole(ctx, Role{ID: "role_prior", Name: "prior", Abilities: []string{"read"}, Visibility: RoleVisibilityAll}); err != nil {
		t.Fatal(err)
	}
	_ = db.SetUserRole(ctx, "u_del", "role_prior")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, "u_del", "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteRole(ctx, "role_prior"); !errors.Is(err, ErrRoleInUse) {
		t.Fatalf("DeleteRole = %v, want ErrRoleInUse", err)
	}
}
