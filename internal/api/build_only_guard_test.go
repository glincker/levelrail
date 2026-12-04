package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildOnlyRepoRefusesDeployPaths(t *testing.T) {
	rt, db, cookie := stackFixture(t)
	ctx := context.Background()
	if err := db.CreateBuildOnlyService(ctx, "onlybuilds"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ method, path, body string }{
		"image deploy": {http.MethodPost, "/api/v1/apps/onlybuilds/deploys", `{"image":"nginx:1"}`},
		"app update":   {http.MethodPut, "/api/v1/apps/onlybuilds", `{"image":"nginx:1","port":80}`},
	} {
		code, body := teamDo(t, rt, c.method, c.path, c.body, withCookie(cookie))
		if code != http.StatusConflict || !strings.Contains(body, buildOnlyDeployMessage) {
			t.Errorf("%s = %d %s, want 409 build only", name, code, body)
		}
	}
	gs := store.GitSource{ServiceName: "onlybuilds", Branch: "main"}
	status, msg := rt.processGitPushWebhookPayload(ctx, "onlybuilds", gs,
		[]byte(`{"ref":"refs/heads/main","after":"0123456789012345678901234567890123456789"}`), http.Header{"X-Github-Event": {"push"}})
	if status != http.StatusOK || msg != buildOnlyWebhookMessage {
		t.Errorf("push webhook = %d %q", status, msg)
	}
	if status, msg := rt.deployFromGitSource(ctx, "onlybuilds", gs, "main", "", nil); status != http.StatusConflict || msg != buildOnlyDeployMessage {
		t.Errorf("git deploy = %d %q", status, msg)
	}
	svc, err := db.GetDesiredService(ctx, "onlybuilds")
	if err != nil || !svc.BuildOnly() || svc.Image != "" || svc.Port != 0 {
		t.Fatalf("service changed: %+v %v", svc, err)
	}
}

func TestCIReposOtherOrg(t *testing.T) {
	f := newOrgFixture(t)
	ctx := context.Background()
	for name, proj := range map[string]string{"a-ci": projA, "b-ci": projB} {
		if err := f.db.CreateBuildOnlyService(ctx, name); err != nil {
			t.Fatal(err)
		}
		if err := f.db.UpdateServiceProject(ctx, name, proj); err != nil {
			t.Fatal(err)
		}
	}
	for label, c := range map[string]*http.Cookie{"org B owner": f.bOwner, "org A owner": f.cookies[store.TeamRoleOwner]} {
		for _, req := range []struct{ method, path, body string }{
			{http.MethodGet, "/api/v1/ci/repos", ""},
			{http.MethodPost, "/api/v1/ci/repos", `{"name":"tenant-ci"}`},
			{http.MethodDelete, "/api/v1/ci/repos/b-ci", ""},
			{http.MethodPost, "/api/v1/ci/repos/a-ci/convert", `{"port":3000}`},
		} {
			if code, body := teamDo(t, f.rt, req.method, req.path, req.body, withCookie(c)); code != http.StatusForbidden && code != http.StatusNotFound {
				t.Errorf("%s %s %s = %d %s, want refused", label, req.method, req.path, code, body)
			}
		}
	}
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/ci/repos", "", withCookie(f.dual))
	if code != http.StatusOK || !strings.Contains(body, "a-ci") || strings.Contains(body, "b-ci") {
		t.Errorf("default and org A member list = %d %s", code, body)
	}
	for _, req := range []struct{ method, path, body string }{
		{http.MethodDelete, "/api/v1/ci/repos/b-ci", ""},
		{http.MethodPost, "/api/v1/ci/repos/b-ci/convert", `{"port":3000}`},
	} {
		if code, body := teamDo(t, f.rt, req.method, req.path, req.body, withCookie(f.dual)); code != http.StatusNotFound {
			t.Errorf("outsider %s %s = %d %s, want 404", req.method, req.path, code, body)
		}
	}
	for _, name := range []string{"a-ci", "b-ci"} {
		if svc, err := f.db.GetDesiredService(ctx, name); err != nil || !svc.BuildOnly() {
			t.Errorf("%s changed: %+v %v", name, svc, err)
		}
	}
}

func TestTopologyAndUnmanagedOtherOrg(t *testing.T) {
	f := newOrgFixture(t)
	scoped := "scoped-secret-topology"
	if err := f.db.SaveAPIToken(t.Context(), store.APIToken{ID: "tok-topo", Name: "tok-topo", TokenHash: hashToken(scoped), Abilities: []string{AbilityRead}, OwnerUserID: f.members[store.TeamRoleOwner].ID}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetAPITokenScope(t.Context(), store.APITokenScope{TokenID: "tok-topo", TeamID: teamA, Role: store.TeamRoleOwner}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/topology", "/api/v1/topology?format=mermaid", "/api/v1/topology?format=dot", "/api/v1/iac/unmanaged"} {
		for label, auth := range map[string]func(*http.Request){
			"org A owner": withCookie(f.cookies[store.TeamRoleOwner]), "org B owner": withCookie(f.bOwner), "org A token": bearer(scoped),
		} {
			if code, body := teamDo(t, f.rt, http.MethodGet, path, "", auth); code != http.StatusForbidden {
				t.Errorf("%s %s = %d %s, want 403", label, path, code, body)
			}
		}
		code, body := teamDo(t, f.rt, http.MethodGet, path, "", withCookie(f.dual))
		if code != http.StatusOK || !strings.Contains(body, appA) {
			t.Errorf("default and org A member %s = %d %s", path, code, body)
		}
		if strings.Contains(body, appB) || strings.Contains(body, dbB) || orgLeakIn(body) != "" {
			t.Errorf("%s names org B: %s", path, body)
		}
		if code, body := teamDo(t, f.rt, http.MethodGet, path, "", withCookie(f.root)); code != http.StatusOK || !strings.Contains(body, appB) {
			t.Errorf("root %s = %d %s", path, code, body)
		}
	}
}
