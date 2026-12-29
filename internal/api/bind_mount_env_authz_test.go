package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func seedMountedProjectApp(t *testing.T, db *store.DB, abilities []string) string {
	t.Helper()
	ctx := context.Background()
	seedScopeProject(t, db)
	token := bindMountApp(t, db, abilities)
	if err := db.UpdateServiceProject(ctx, "web", "proj_s"); err != nil {
		t.Fatalf("set project: %v", err)
	}
	return token
}

func TestBindMountApp_SharedRunKeysNeedRoot(t *testing.T) {
	writer := []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}
	for name, tc := range map[string]struct{ method, path, body string }{
		"project env":    {http.MethodPut, "/api/v1/projects/proj_s/env", `{"NODE_OPTIONS":"--require /tmp/x.js"}`},
		"project secret": {http.MethodPut, "/api/v1/projects/proj_s/env/secrets/NODE_OPTIONS", `{"value":"--require /tmp/x.js"}`},
		"vault env":      {http.MethodPut, "/api/v1/apps/web/vault-env/NODE_OPTIONS", `{"path":"a","key":"b"}`},
		"secret request": {http.MethodPost, "/api/v1/apps/web/secret-requests", `{"fields":["NODE_OPTIONS"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouterWithSecrets(t, &fakeSecretSetter{})
			token := seedMountedProjectApp(t, db, writer)

			rec := serve(rt, bearerRequest(tc.method, tc.path, tc.body, token))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestBindMountApp_PlainSharedKeyStaysOpen(t *testing.T) {
	rt, db := newTestRouter(t)
	token := seedMountedProjectApp(t, db, []string{AbilityRead, AbilityWrite})

	rec := serve(rt, bearerRequest(http.MethodPut, "/api/v1/projects/proj_s/env", `{"LOG_LEVEL":"debug"}`, token))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestBindMountApp_JoiningRunKeysNeedsRoot(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	seedScopeProject(t, db)
	token := bindMountApp(t, db, []string{AbilityRead, AbilityWrite, AbilityDeploy})
	if err := db.SetProjectEnvVars(ctx, "proj_s", map[string]string{"NODE_OPTIONS": "--require /tmp/x.js"}); err != nil {
		t.Fatalf("seed env: %v", err)
	}

	rec := serve(rt, bearerRequest(http.MethodPut, "/api/v1/apps/web/project", `{"project_id":"proj_s"}`, token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "web")
	if err != nil || got.ProjectID != "" {
		t.Fatalf("app = %+v, err = %v, want it unmoved", got, err)
	}
}

func TestDeployToken_InstallsIntoProject(t *testing.T) {
	for name, tc := range map[string]struct {
		path, body string
		want       int
	}{
		"compose":  {"/api/v1/apps/stack/compose?project_id=proj_s", "services:\n  web:\n    image: nginx:1\n", http.StatusOK},
		"template": {"/api/v1/service-templates/opensearch/install", `{"name":"os","project_id":"proj_s"}`, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouterWithComposeSecrets(t)
			seedScopeProject(t, db)
			const token = "deploy-project-token" //nolint:gosec // fake fixture, not a real credential
			if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "dp", Name: "dp", TokenHash: hashToken(token), Abilities: []string{AbilityRead, AbilityDeploy}}); err != nil {
				t.Fatalf("save token: %v", err)
			}

			rec := serve(rt, bearerRequest(http.MethodPost, tc.path, tc.body, token))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
