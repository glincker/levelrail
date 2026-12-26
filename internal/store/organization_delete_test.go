package store

import (
	"context"
	"testing"
)

func TestDeleteOrganization_DropsMemberAbilities(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, Organization{ID: "org_gone", Name: "gone", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedTeamUser(t, db, "m1", "org_gone", TeamRoleDeveloper, TeamRoleAbilities(TeamRoleDeveloper))

	if err := db.DeleteOrganization(ctx, "org_gone"); err != nil {
		t.Fatalf("DeleteOrganization = %v", err)
	}
	u, err := db.GetUserByID(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Abilities) != 0 {
		t.Errorf("member of a deleted team keeps abilities %v, want none", u.Abilities)
	}
}
