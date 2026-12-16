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

func TestMoveTeamAuthzAndDryRun(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	path := "/api/v1/projects/" + projA + "/organization"
	put := func(cookie *http.Cookie, query, team string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, path+query, `{"org_id":"`+team+`"}`))
		return rec
	}
	wantTeam := func(want string) {
		t.Helper()
		if got, err := f.db.TeamOfProject(ctx, projA); err != nil || got != want {
			t.Fatalf("project team = %q %v, want %s", got, err, want)
		}
	}
	admin := f.members[store.TeamRoleAdmin]
	cookie := f.cookies[store.TeamRoleAdmin]

	for _, team := range []string{teamB, store.DefaultTeamID, ""} {
		if rec := put(cookie, "?dry_run=true", team); rec.Code != http.StatusForbidden {
			t.Fatalf("admin of one team, dest %q = %d %s, want 403", team, rec.Code, rec.Body.String())
		}
	}
	if err := f.db.AddTeamMember(ctx, teamB, admin.ID, store.TeamRoleAdmin); err != nil {
		t.Fatal(err)
	}
	rec := put(cookie, "?dry_run=true", teamB)
	var plan store.ProjectMovePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK || plan.ToTeamID != teamB || len(plan.Apps) == 0 {
		t.Fatalf("dry run = %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	wantTeam(teamA)

	if rec := put(cookie, "", teamB); rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	wantTeam(teamB)
	for team, action := range map[string]string{teamA: "project.moved_out", teamB: "project.moved_in"} {
		events, err := f.db.ListTeamEvents(ctx, team, 20)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range events {
			found = found || e.Action == action
		}
		if !found {
			t.Errorf("team %s has no %s event", team, action)
		}
	}
}

func TestMoveTeamRefusesOwnerlessToken(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	const plain = "ownerless-move-token"
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_ownerless", Name: "ownerless", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/projects/"+projA+"/organization", strings.NewReader(`{"org_id":"`+teamB+`"}`))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("owner-less token move = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if got, err := f.db.TeamOfProject(ctx, projA); err != nil || got != teamA {
		t.Fatalf("project team = %q %v, want %s", got, err, teamA)
	}
}
