package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBulkSetEnvironmentRefusesHiddenEnvironment(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	if err := f.db.SaveEnvironment(ctx, store.Environment{ID: "env_hidden", ProjectID: projA, Name: "hidden", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	// Only the default team reaches bulk actions, the team gate refuses the others.
	u, err := f.rt.createLocalUserInTeam(ctx, "bulk-dev@instance.test", "", teamMatrixPassword,
		store.TeamRoleAbilities(store.TeamRoleDeveloper), store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	// The app is in team A's project, so they are a member there too.
	if err := f.db.AddTeamMember(ctx, teamA, u.ID, store.TeamRoleDeveloper); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, f.rt, u.ID)
	attachTestPolicy(t, f.db, "deny-env-hidden", "Deny", "*", "environment:env_hidden", store.PrincipalTypeUser, u.ID)
	for _, body := range []string{
		`{"action":"set-environment","names":["` + appA + `"],"value":"env_hidden","dry_run":true}`,
		`{"action":"set-environment","names":["` + appA + `"],"value":"hidden"}`,
	} {
		code, got := teamDo(t, f.rt, http.MethodPost, "/api/v1/apps/bulk", body, withCookie(cookie))
		if code != http.StatusMultiStatus || !strings.Contains(got, `"skipped"`) {
			t.Errorf("bulk %s = %d %s, want a skipped row", body, code, got)
		}
	}
	svc, err := f.db.GetDesiredService(ctx, appA)
	if err != nil || svc.EnvironmentID != envA {
		t.Fatalf("app environment = %v, %v; want %s", svc, err, envA)
	}
}
