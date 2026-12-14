package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestCloudflareGrantOrgIsolation(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, Organization{ID: "org_other", Name: "Other", Slug: "other", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	g := CloudflareGrant{ID: "cfg_1", OrgID: DefaultTeamID, TeamID: DefaultTeamID, Scope: "account", Actions: []string{CloudflareActionView}, CreatedBy: "u", CreatedAt: time.Now().UTC()}
	if err := db.CreateCloudflareGrant(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, g); err == nil {
		t.Fatal("duplicate id accepted")
	}
	g2 := g
	g2.ID = "cfg_2"
	if err := db.CreateCloudflareGrant(ctx, g2); !errors.Is(err, ErrCloudflareGrantExists) {
		t.Fatalf("same org team scope: err = %v, want exists", err)
	}
	if _, err := db.GetCloudflareGrant(ctx, "org_other", "cfg_1"); !errors.Is(err, ErrCloudflareGrantNotFound) {
		t.Errorf("cross org get: err = %v", err)
	}
	if rows, _ := db.ListCloudflareGrants(ctx, "org_other", "", ""); len(rows) != 0 {
		t.Errorf("cross org list leaked %d rows", len(rows))
	}
	if rows, _ := db.ListCloudflareGrantsForTeams(ctx, "org_other", []string{DefaultTeamID}); len(rows) != 0 {
		t.Errorf("cross org team list leaked %d rows", len(rows))
	}
	if err := db.DeleteCloudflareGrant(ctx, "org_other", "cfg_1"); !errors.Is(err, ErrCloudflareGrantNotFound) {
		t.Errorf("cross org delete: err = %v", err)
	}
	if rows, _ := db.ListCloudflareGrants(ctx, DefaultTeamID, "", ""); len(rows) != 1 {
		t.Errorf("grant lost: %d rows", len(rows))
	}
}

func TestSSOMappedTeamsKeepManualMembership(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"team_a", "team_b"} {
		if err := db.SaveOrganization(ctx, Organization{ID: id, Name: id, Slug: id, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	seedTeamUser(t, db, "u1", "", "", []string{"read"})
	if err := db.AddTeamMember(ctx, "team_b", "u1", TeamRoleViewer); err != nil {
		t.Fatal(err)
	}
	added, _, err := db.SyncSSOMappedTeams(ctx, "u1", []string{"team_a", "team_b"})
	if err != nil || !slices.Equal(added, []string{"team_a"}) {
		t.Fatalf("join: added=%v err=%v", added, err)
	}
	_, removed, err := db.SyncSSOMappedTeams(ctx, "u1", nil)
	if err != nil || !slices.Equal(removed, []string{"team_a"}) {
		t.Fatalf("leave: removed=%v err=%v", removed, err)
	}
	if _, err := db.TeamMemberRole(ctx, "team_b", "u1"); err != nil {
		t.Errorf("manual membership removed: %v", err)
	}
	if _, err := db.TeamMemberRole(ctx, "team_a", "u1"); !errors.Is(err, ErrTeamMemberNotFound) {
		t.Errorf("mapped membership kept: %v", err)
	}
}

func TestSSOMappedTeamsManualAddAfterSyncSticks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveOrganization(ctx, Organization{ID: "team_a", Name: "a", Slug: "a", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	seedTeamUser(t, db, "u1", "", "", []string{"read"})
	if _, _, err := db.SyncSSOMappedTeams(ctx, "u1", []string{"team_a"}); err != nil {
		t.Fatal(err)
	}
	// An admin removes and re-adds the person by hand: it is theirs now, not the sync's.
	if err := db.RemoveTeamMember(ctx, "team_a", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddTeamMember(ctx, "team_a", "u1", TeamRoleViewer); err != nil {
		t.Fatal(err)
	}
	if _, removed, err := db.SyncSSOMappedTeams(ctx, "u1", nil); err != nil || len(removed) != 0 {
		t.Fatalf("sync removed a manual membership: removed=%v err=%v", removed, err)
	}
	if _, err := db.TeamMemberRole(ctx, "team_a", "u1"); err != nil {
		t.Errorf("manual membership gone: %v", err)
	}
}
