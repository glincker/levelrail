package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func effectiveGet(t *testing.T, f *teamFixture, cookie *http.Cookie, query string) (int, effectiveAccessResponse) {
	t.Helper()
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/access/effective?"+query, "", withCookie(cookie))
	var out effectiveAccessResponse
	_ = json.Unmarshal([]byte(body), &out)
	return code, out
}

func findProject(res effectiveAccessResponse, id string) *effectiveProject {
	for i := range res.Projects {
		if res.Projects[i].ID == id {
			return &res.Projects[i]
		}
	}
	return nil
}

func TestEffectiveAccessViewerTokenAndDenied(t *testing.T) {
	f := newTeamFixture(t)
	viewer := f.members[store.TeamRoleViewer]

	code, res := effectiveGet(t, f, f.cookies[store.TeamRoleAdmin], "user="+viewer.ID)
	if code != http.StatusOK {
		t.Fatalf("team admin = %d", code)
	}
	p := findProject(res, projA)
	if p == nil || len(p.Apps) == 0 || !slices.Equal(p.Apps[0].Abilities, []string{AbilityRead}) {
		t.Fatalf("viewer on project A = %+v", p)
	}
	if findProject(res, projB) != nil {
		t.Error("a team admin saw another team's project")
	}

	root := loginTestSession(t, f.rt, f.db)
	_, res = effectiveGet(t, f, root, "user="+viewer.ID)
	if b := findProject(res, projB); b == nil || len(b.Abilities) != 0 || (len(b.Apps) > 0 && len(b.Apps[0].Abilities) != 0) {
		t.Errorf("viewer on project B = %+v", b)
	}

	if err := f.db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok-eff", Name: "eff", TokenHash: hashToken("tok-fake"), Abilities: []string{AbilityRead, AbilityDeploy}, OwnerUserID: f.members[store.TeamRoleDeveloper].ID}); err != nil {
		t.Fatal(err)
	}
	_, res = effectiveGet(t, f, f.cookies[store.TeamRoleOwner], "token=tok-eff")
	p = findProject(res, projA)
	if p == nil || len(p.Apps) == 0 || !slices.Equal(p.Apps[0].Abilities, []string{AbilityRead, AbilityDeploy}) {
		t.Fatalf("scoped token on project A = %+v", p)
	}

	if err := f.db.RevokeAPIToken(context.Background(), "tok-eff"); err != nil {
		t.Fatal(err)
	}
	_, res = effectiveGet(t, f, f.cookies[store.TeamRoleOwner], "token=tok-eff")
	if len(res.Subject.Abilities) != 0 || len(res.Policies) != 0 {
		t.Errorf("revoked token abilities=%v policies=%v, want none", res.Subject.Abilities, res.Policies)
	}

	if code, _ := effectiveGet(t, f, f.cookies[store.TeamRoleDeveloper], "user="+viewer.ID); code != http.StatusForbidden {
		t.Errorf("developer asking about another user = %d, want 403", code)
	}
}

func TestInviteProjectsAndLanding(t *testing.T) {
	f := newTeamFixture(t)
	if code, _ := createInvite(t, f, store.TeamRoleOwner, `{"role":"developer","project_ids":["`+projB+`"]}`); code != http.StatusBadRequest {
		t.Errorf("invite for another team's project = %d, want 400", code)
	}
	if code, _ := createInvite(t, f, store.TeamRoleAdmin, `{"role":"admin"}`); code != http.StatusForbidden {
		t.Errorf("invite above inviter role = %d, want 403", code)
	}
	code, inv := createInvite(t, f, store.TeamRoleOwner, `{"role":"developer","project_ids":["`+projA2+`","`+projA+`"]}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d", code)
	}
	if code, body := teamDo(t, f.rt, http.MethodPost, "/api/v1/team-invites/accept", `{"token":"`+inv.Token+`","email":"land@x.test","password":"`+teamMatrixPassword+`"}`, nil); code != http.StatusOK {
		t.Fatalf("accept = %d %s", code, body)
	}
	u, err := f.db.GetUserByEmail(context.Background(), "land@x.test")
	if err != nil {
		t.Fatal(err)
	}
	prefs, _ := f.db.GetUserPreferences(context.Background(), u.ID)
	if prefs.LandingPage != "/projects/"+projA2 {
		t.Errorf("landing page = %q", prefs.LandingPage)
	}
}
