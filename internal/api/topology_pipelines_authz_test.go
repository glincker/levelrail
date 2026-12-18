package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const topoDeployYAML = "version: 1\nname: x\njobs:\n  ship:\n    steps:\n      - uses: deploy\n        with:\n          service: a-web\n"

// topologyPipelineLabels returns the status and the pipeline node labels of one topology call.
func topologyPipelineLabels(t *testing.T, rt *Router, cookie *http.Cookie, path string) (int, map[string]bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
	got := map[string]bool{}
	if rec.Code != http.StatusOK {
		return rec.Code, got
	}
	var g topologyGraph
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindPipeline {
			got[n.Label] = true
		}
	}
	return rec.Code, got
}

func TestTopologyPipelinesThroughRealAuthz(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	now := time.Now()
	for id, owner := range map[string]string{
		"pl_app":  appA,
		"pl_proj": store.ProjectPipelineOwner(projA),
		"pl_oth":  store.ProjectPipelineOwner(projB),
		"pl_inst": store.InstancePipelineOwner(),
	} {
		if _, err := f.db.SavePipeline(ctx, store.Pipeline{ID: id, AppName: owner, Name: id, YAML: topoDeployYAML, Enabled: true, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}

	root := storeUserWithAbilitiesForTest(t, f.db, "root@topo.test", []string{AbilityRoot})
	// Read access with the project itself denied.
	appOnly := storeUserWithAbilitiesForTest(t, f.db, "apponly@topo.test", []string{AbilityRead})
	if err := f.db.SavePolicy(ctx, store.Policy{ID: "pol_topo_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["project:` + projA + `"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.AttachPolicy(ctx, "att_topo", "pol_topo_deny", store.PrincipalTypeUser, appOnly.ID); err != nil {
		t.Fatal(err)
	}
	// A restricted role limited to the environment of the app.
	restricted := storeUserWithAbilitiesForTest(t, f.db, "restricted@topo.test", []string{AbilityRead})
	if err := f.db.CreateRole(ctx, store.Role{ID: "role_topo_vis", Name: "vis", Abilities: []string{AbilityRead}, Visibility: store.RoleVisibilityGranted}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserRole(ctx, restricted.ID, "role_topo_vis"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetUserEnvironmentGrants(ctx, restricted.ID, []string{envA}); err != nil {
		t.Fatal(err)
	}

	global, proj := "/api/v1/topology", "/api/v1/projects/"+projA+"/topology"
	type want struct{ app, project, other, instance bool }
	cases := []struct {
		name   string
		cookie *http.Cookie
		path   string
		want   want
	}{
		{"root global", sessionCookieForTest(t, f.rt, root.ID), global, want{true, true, true, true}},
		{"root project route", sessionCookieForTest(t, f.rt, root.ID), proj, want{true, true, false, true}},
		{"project denied global", sessionCookieForTest(t, f.rt, appOnly.ID), global, want{}},
		{"project denied project route", sessionCookieForTest(t, f.rt, appOnly.ID), proj, want{}},
		{"restricted global", sessionCookieForTest(t, f.rt, restricted.ID), global, want{}},
		{"restricted project route", sessionCookieForTest(t, f.rt, restricted.ID), proj, want{}},
		{"team member global", f.cookies[store.TeamRoleDeveloper], global, want{}},
		{"team member project route", f.cookies[store.TeamRoleDeveloper], proj, want{app: true, project: true}},
	}
	for _, c := range cases {
		code, got := topologyPipelineLabels(t, f.rt, c.cookie, c.path)
		if code == http.StatusForbidden || code == http.StatusNotFound {
			// A refused route shows nothing, which is also a pass for a denied caller.
			if c.want != (want{}) {
				t.Errorf("%s: status %d for an authorized caller", c.name, code)
			}
			continue
		}
		if code != http.StatusOK {
			t.Fatalf("%s: status %d", c.name, code)
		}
		have := want{got["pl_app"], got["pl_proj"], got["pl_oth"], got["pl_inst"]}
		if have != c.want {
			t.Errorf("%s: pipelines %+v, want %+v", c.name, have, c.want)
		}
	}
}
