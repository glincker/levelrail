package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// Team A saves a template from its project: team B cannot list, read, install
// or delete it, team A and root can.
func TestCustomTemplates_TeamScope(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	u, err := f.rt.createLocalUserInTeam(ctx, "owner@team-b.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleOwner), teamB, store.TeamRoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	bCookie := sessionCookieForTest(t, f.rt, u.ID)
	do := func(method, path, body string, role string, teamBMember bool) *httptest.ResponseRecorder {
		cookie := f.cookies[role]
		if teamBMember {
			cookie = bCookie
		}
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	rec := do(http.MethodPost, "/api/v1/projects/"+projA+"/save-as-template", `{"name":"A stack"}`, "owner", false)
	if rec.Code != http.StatusCreated {
		t.Fatalf("save status = %d: %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || saved.ID == "" {
		t.Fatalf("decode save: %v %s", err, rec.Body.String())
	}

	// Team B sees nothing of it.
	rec = do(http.MethodGet, "/api/v1/templates/custom", "", "", true)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), saved.ID) {
		t.Fatalf("team B list = %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodGet, "/api/v1/service-templates/"+saved.ID, "", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("team B get = %d", rec.Code)
	}
	if rec = do(http.MethodPost, "/api/v1/service-templates/"+saved.ID+"/deploy", "", "", true); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Fatalf("team B install = %d", rec.Code)
	}
	if rec = do(http.MethodDelete, "/api/v1/templates/custom/"+saved.ID, "", "", true); rec.Code != http.StatusNotFound {
		t.Fatalf("team B delete = %d", rec.Code)
	}

	// Team A member and root can read it.
	rec = do(http.MethodGet, "/api/v1/templates/custom", "", "viewer", false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), saved.ID) {
		t.Fatalf("team A list = %d %s", rec.Code, rec.Body.String())
	}
	if rec = do(http.MethodGet, "/api/v1/service-templates/"+saved.ID, "", "viewer", false); rec.Code != http.StatusOK {
		t.Fatalf("team A get = %d", rec.Code)
	}
	root := loginTestSession(t, f.rt, f.db)
	rec = httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, root, http.MethodGet, "/api/v1/service-templates/"+saved.ID, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("root get = %d", rec.Code)
	}
	if rec = do(http.MethodDelete, "/api/v1/templates/custom/"+saved.ID, "", "owner", false); rec.Code != http.StatusNoContent {
		t.Fatalf("team A delete = %d", rec.Code)
	}
}

// A team viewer holding flat write is still capped by the team role on delete.
func TestCustomTemplates_DeleteCappedByTeamRole(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		role string
		want int
	}{{store.TeamRoleViewer, http.StatusForbidden}, {store.TeamRoleDeveloper, http.StatusNoContent}} {
		id := "custom-" + tc.role
		if err := f.db.SaveCustomTemplate(ctx, store.CustomTemplate{ID: id, Name: id, Compose: "services: {}", CreatedAt: "now", UpdatedAt: "now", TeamID: teamA, SourceProjectID: projA}); err != nil {
			t.Fatal(err)
		}
		u, err := f.rt.createLocalUserInTeam(ctx, tc.role+"-w@team-a.test", "", teamMatrixPassword, store.TeamRoleAbilities(store.TeamRoleOwner), teamA, tc.role)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, f.rt, u.ID), http.MethodDelete, "/api/v1/templates/custom/"+id, ""))
		if rec.Code != tc.want {
			t.Fatalf("%s delete = %d, want %d: %s", tc.role, rec.Code, tc.want, rec.Body.String())
		}
	}
}
