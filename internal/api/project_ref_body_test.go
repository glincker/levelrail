package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestProjectAssignmentHonorsIAMDenyAndVisibility(t *testing.T) {
	f := newTeamFixture(t)
	u := f.members[store.TeamRoleDeveloper]
	attachTestPolicy(t, f.db, "deny-proj-a2", "Deny", "*", "project:"+projA2, store.PrincipalTypeUser, u.ID)
	cookie := f.cookies[store.TeamRoleDeveloper]
	move := `{"project_id":"` + projA2 + `"}`
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/apps", `{"name":"denied-app","image":"nginx:1","port":80,"project_id":"` + projA2 + `"}`},
		{http.MethodPost, "/api/v1/databases", `{"name":"denied-db","engine":"postgres","version":"16","project_id":"` + projA2 + `"}`},
		{http.MethodPut, "/api/v1/apps/" + appA + "/project", move},
		{http.MethodPut, "/api/v1/databases/" + dbA + "/project", move},
	} {
		code, body := teamDo(t, f.rt, tc.method, tc.path, tc.body, withCookie(cookie))
		if code != http.StatusBadRequest {
			t.Errorf("%s %s = %d %s, want 400 unknown project_id", tc.method, tc.path, code, body)
		}
	}
}
