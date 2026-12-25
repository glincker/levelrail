package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const iacSourceDoc = `version: 1
kind: App
metadata: {name: shop}
spec:
  source: {repository: "https://github.com/acme/shop", branch: main, trigger: manual}
  service:
    build: {type: dockerfile}
    port: 3000
`

func TestIaCSourceThroughRouter(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	body := iacRequestBody(t, iacSourceDoc, map[string]any{"source": "ci", "no_deploy": true})
	var applied iacApplyResponse
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", body), &applied); code != http.StatusOK || !applied.Result.OK() {
		t.Fatalf("apply = %d %+v", code, applied)
	}
	gs, err := db.GetGitSource(t.Context(), "shop")
	if err != nil || gs.RepoURL != "https://github.com/acme/shop" || gs.TriggerMode != "manual" {
		t.Fatalf("git source = %+v %v", gs, err)
	}
	var plan iacPlanResponse
	iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", body), &plan)
	if plan.Plan.Pending() || plan.Plan.Summary.Error > 0 {
		t.Fatalf("plan after apply = %+v", plan.Plan.Changes)
	}
}

// A caller who may create the app but not connect a repository is refused in
// the plan, and an apply leaves no half made app behind.
func TestIaCSourceRefusedBeforeAnyWrite(t *testing.T) {
	cases := []struct {
		name      string
		abilities []string
		deny      string
	}{
		{"token without write:sensitive", []string{AbilityRead, AbilityWrite, AbilityDeploy}, ""},
		{"explicit deny on the new name", []string{AbilityRoot}, `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["app:shop"]}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
			token := seedApproverToken(t, db, "ci", tc.abilities)
			if tc.deny != "" {
				if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_src", Name: "deny", Document: tc.deny}); err != nil {
					t.Fatal(err)
				}
				if err := db.AttachPolicy(t.Context(), "att_src", "pol_src", store.PrincipalTypeToken, "ci"); err != nil {
					t.Fatal(err)
				}
			}
			body := iacRequestBody(t, iacSourceDoc, map[string]any{"source": "ci"})
			if _, out := rawCall(t, rt, bearerRequest(http.MethodPost, "/api/v1/apply/plan", body, token)); !strings.Contains(out, "permission_denied") {
				t.Fatalf("plan = %s", out)
			}
			rawCall(t, rt, bearerRequest(http.MethodPost, "/api/v1/apply", body, token))
			if _, err := db.GetDesiredService(t.Context(), "shop"); err == nil {
				t.Fatal("a refused apply created the app")
			}
		})
	}
}

func TestIaCSourceAccessTeamScopedConnection(t *testing.T) {
	rt, _ := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	r := httptest.NewRequest(http.MethodPost, "/", nil).WithContext(teamScopedCtx())
	if err := rt.iacSourceAccess(r)(iac.AppTarget{App: "shop"}, true); err == nil || err.Error() != gitConnAdminOnly {
		t.Fatalf("team scoped connection = %v", err)
	}
}

func TestAuthorizeSourceConnection(t *testing.T) {
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	conn := store.GitConnection{ID: "gc_1", Provider: gitProviderGitLab, Label: "acme", Host: "git.example.com", InstanceURL: "https://git.example.com",
		ClientID: "c", SecretsKey: store.GitConnectionSecretsKey("gc_1"), CreatedAt: "2026-10-01T00:00:00Z"}
	if err := db.CreateGitConnection(t.Context(), conn); err != nil {
		t.Fatal(err)
	}
	put := func(repo, id string) (int, string) {
		return rawCall(t, rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/git-source", `{"repo_url":"`+repo+`","connection_id":"`+id+`"}`))
	}
	for _, tc := range []struct{ name, repo, id string }{
		{"another host", "https://evil.example.net/a/b", "gc_1"},
		{"cleartext", "http://git.example.com/a/b", "gc_1"},
		{"another port", "https://git.example.com:8443/a/b", "gc_1"},
		{"unknown id", "https://git.example.com/a/b", "gc_nope"},
	} {
		if code, out := put(tc.repo, tc.id); code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", tc.name, code, out)
		}
	}
	if _, err := db.GetGitSource(t.Context(), "web"); err == nil {
		t.Fatal("a refused connection saved the repository")
	}
	if code, out := put("https://git.example.com/a/b", "gc_1"); code != http.StatusCreated {
		t.Fatalf("matching host = %d %s", code, out)
	}
	if gs, err := db.GetGitSource(t.Context(), "web"); err != nil || gs.ConnectionID != "gc_1" {
		t.Fatalf("connection not attached: %+v %v", gs, err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/", nil).WithContext(teamScopedCtx())
	if rt.authorizeSourceConnection(rec, r, "gc_1", "https://git.example.com/a/b") || rec.Code != http.StatusForbidden {
		t.Fatalf("team scoped caller = %d, want 403", rec.Code)
	}
}

// The new app lands in a project and environment whose denies already count,
// so the plan refuses it instead of leaving an app without its repository.
func TestIaCAccessChecksProjectAndEnvironment(t *testing.T) {
	placed := strings.Replace(iacSourceDoc, "spec:\n", "spec:\n  project: core\n  environment: prod\n", 1)
	snapshot := `version: 1
kind: App
metadata: {name: shop}
spec:
  project: core
  environment: prod
  preDeploySnapshot: {mode: "on"}
  service:
    build: {type: image, image: "ghcr.io/acme/shop:1"}
    port: 3000
`
	for _, tc := range []struct{ name, doc, action, resource string }{
		{"source, project", placed, AbilityWriteSensitive, "project:proj_1"},
		{"source, environment", placed, AbilityWriteSensitive, "environment:env_1"},
		{"snapshot, environment", snapshot, AbilityDeploy, "environment:env_1"},
		{"allowed", placed, AbilityWriteSensitive, "project:other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
			token := seedApproverToken(t, db, "ci", []string{AbilityRoot})
			const at = "2026-10-01T00:00:00Z"
			if err := db.SaveProject(t.Context(), store.Project{ID: "proj_1", Name: "core", CreatedAt: at}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveEnvironment(t.Context(), store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "prod", CreatedAt: at}); err != nil {
				t.Fatal(err)
			}
			deny := `{"Statement":[{"Effect":"Deny","Action":["` + tc.action + `"],"Resource":["` + tc.resource + `"]}]}`
			if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_place", Name: "deny", Document: deny}); err != nil {
				t.Fatal(err)
			}
			if err := db.AttachPolicy(t.Context(), "att_place", "pol_place", store.PrincipalTypeToken, "ci"); err != nil {
				t.Fatal(err)
			}
			_, out := rawCall(t, rt, bearerRequest(http.MethodPost, "/api/v1/apply/plan", iacRequestBody(t, tc.doc, map[string]any{"source": "ci"}), token))
			if refused := strings.Contains(out, "permission_denied"); refused != (tc.name != "allowed") {
				t.Fatalf("plan = %s", out)
			}
		})
	}
}

func TestIaCSourceWaitForCIWithoutAReader(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	doc := strings.Replace(iacSourceDoc, "trigger: manual", "waitForCI: true", 1)
	_, out := rawCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply", iacRequestBody(t, doc, map[string]any{"source": "ci"})))
	if !strings.Contains(out, iac.CodeGitSourceRefused) {
		t.Fatalf("apply = %s", out)
	}
	if _, err := db.GetDesiredService(t.Context(), "shop"); err == nil {
		t.Fatal("a refused apply created the app")
	}
}

func TestIaCPlanNamesUncheckedImageRules(t *testing.T) {
	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	setOrgPolicy(t, rt, cookie, `{"allowed_registries":{"mode":"enforce","values":["ghcr.io"]}}`)
	var plan iacPlanResponse
	iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apply/plan", iacRequestBody(t, iacSourceDoc, nil)), &plan)
	if c := plan.Plan.Changes[0]; c.Action != iac.ActionCreate || !strings.Contains(strings.Join(c.Warnings, " "), "allowed_registries") {
		t.Fatalf("change = %+v", c)
	}
}

func TestStackDeployWeakenIsAudited(t *testing.T) {
	rt, db := newTestRouter(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/stacks/base/apply", nil)
	rt.auditSettingWeakens(req, "base", 1, iac.ApplyResult{Results: []iac.ItemResult{
		{Status: iac.StatusFailed, Change: iac.Change{Kind: iac.KindApp, Name: "shop"}, Weakened: []string{"deploys no longer wait for CI"}},
	}})
	entries, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{Action: auditStackDeployWeaken})
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Detail, "wait for CI") {
		t.Fatalf("audit rows = %+v %v", entries, err)
	}
}
