package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestMoveDatabaseApprovalOwners(t *testing.T) {
	f := newComposeOwnerFixture(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	du, err := f.rt.createLocalUserInTeam(ctx, "admin@default.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleAdmin), store.DefaultTeamID, store.TeamRoleAdmin)
	must(err)
	defaultAdmin := sessionCookieForTest(t, f.rt, du.ID)
	teamAAdmin := f.cookies[store.TeamRoleAdmin]
	tests := []struct {
		name, database string
		allowed        *http.Cookie
		denied         map[string]*http.Cookie
	}{
		{"other team database", dbB, f.bAdmin, map[string]*http.Cookie{"default admin": defaultAdmin, "team A admin": teamAAdmin}},
		{"own database", dbA, teamAAdmin, map[string]*http.Cookie{"default admin": defaultAdmin, "team B admin": f.bAdmin}},
		{"no owner", "db-gone", f.root, map[string]*http.Cookie{"default admin": defaultAdmin, "team A admin": teamAAdmin, "team B admin": f.bAdmin}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id := "appr_move_" + tc.database
			a := store.DeployApproval{ID: id, ServiceName: tc.database, Action: store.DeployApprovalActionMoveDatabase, Status: store.DeployApprovalStatusPending,
				CreatedAt: "2026-10-01T00:00:00Z", ExpiresAt: "2099-01-01T00:00:00Z"}
			if err := f.db.SaveDeployApproval(ctx, a); err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/deploy-approvals/" + id
			list := func(c *http.Cookie) bool {
				_, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/deploy-approvals?status=all", "", withCookie(c))
				return strings.Contains(body, `"`+id+`"`)
			}
			for who, c := range tc.denied {
				if got := f.code(t, http.MethodGet, path, "", c); got != http.StatusNotFound {
					t.Errorf("%s GET = %d, want 404", who, got)
				}
				for _, verb := range []string{"/approve", "/reject"} {
					if got := f.code(t, http.MethodPost, path+verb, `{"reason":"no"}`, c); got != http.StatusNotFound {
						t.Errorf("%s %s = %d, want 404", who, verb, got)
					}
				}
				if list(c) {
					t.Errorf("%s list shows %s", who, id)
				}
			}
			if !list(tc.allowed) {
				t.Errorf("allowed caller list misses %s", id)
			}
			if got := f.code(t, http.MethodGet, path, "", tc.allowed); got != http.StatusOK {
				t.Errorf("allowed GET = %d, want 200", got)
			}
			if ap, aerr := f.db.GetDeployApproval(context.Background(), id); aerr == nil {
				grantApprovalStepUp(t, f.rt, tc.allowed, ap.ServiceName)
			}
			if got := f.code(t, http.MethodPost, path+"/reject", `{"reason":"no"}`, tc.allowed); got != http.StatusOK {
				t.Errorf("allowed reject = %d, want 200", got)
			}
		})
	}
	voter := store.DeployApproval{ServiceName: dbB, Action: store.DeployApprovalActionMoveDatabase}
	if f.rt.voterAllowed(ctx, voter, store.PrincipalTypeUser, du.ID) {
		t.Error("default admin counts as a voter for a team B database")
	}
}
