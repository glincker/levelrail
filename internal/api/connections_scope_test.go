package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func connectionRefsFor(t *testing.T, rt *Router, token string) []string {
	t.Helper()
	rec := bindingsDo(t, rt, http.MethodGet, "/api/v1/connections", token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Connections []struct {
			Ref string `json:"ref"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	refs := []string{}
	for _, c := range body.Connections {
		refs = append(refs, c.Ref)
	}
	sort.Strings(refs)
	return refs
}

// A read:sensitive caller on the instance team lists and reads only the
// connections their grants reach: instance wide ones, not another team's or an
// app they cannot read.
func TestConnectionsListAndGetAreScopedToTheCaller(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	ctx := context.Background()
	root := testAdminTokenFor(t, f.db)
	for _, id := range []string{"inst", "orga", "orgb", "appa", "appb"} {
		seedRegistryConn(t, f.db, id)
	}
	for ref, scope := range map[string]string{
		"registry:orga": `{"scope_type":"org","scope_id":"` + teamA + `"}`,
		"registry:orgb": `{"scope_type":"org","scope_id":"` + teamB + `"}`,
		"registry:appa": `{"scope_type":"app","scope_id":"` + appA + `"}`,
		"registry:appb": `{"scope_type":"app","scope_id":"` + appB + `"}`,
	} {
		if rec := bindingsDo(t, f.rt, http.MethodPut, "/api/v1/connections/"+ref+"/meta", root, scope); rec.Code != http.StatusOK {
			t.Fatalf("scope %s = %d %s", ref, rec.Code, rec.Body.String())
		}
	}
	u, err := f.rt.createLocalUserInTeam(ctx, "dev@instance.test", "", teamMatrixPassword,
		[]string{AbilityRead, AbilityReadSensitive}, store.DefaultTeamID, store.TeamRoleDeveloper)
	bindingsMust(t, err)
	plain := "scope-list-dev"
	bindingsMust(t, f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-list", Name: "tok-list", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityReadSensitive}, OwnerUserID: u.ID}))

	if got := strings.Join(connectionRefsFor(t, f.rt, plain), ","); got != "registry:inst" {
		t.Errorf("member list = %q, want only the instance connection", got)
	}
	for _, ref := range []string{"registry:orga", "registry:orgb", "registry:appa", "registry:appb"} {
		if rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/connections/"+ref, plain, ""); rec.Code != http.StatusNotFound {
			t.Errorf("member get %s = %d, want 404", ref, rec.Code)
		}
	}
	if got := connectionRefsFor(t, f.rt, root); len(got) != 5 {
		t.Errorf("instance admin list = %v, want all 5", got)
	}
	// A team member is stopped at the gate, never shown another team's data.
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies["developer"], http.MethodGet, "/api/v1/connections", ""))
	if rec.Code != http.StatusForbidden {
		t.Errorf("team member list = %d, want 403", rec.Code)
	}
}
