package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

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

// A database link names its variable, so it is an env write like any other.
func TestBindMountApp_DatabaseLinkRunKeysNeedRoot(t *testing.T) {
	writer := []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}
	for name, tc := range map[string]struct{ method, path, body string }{
		"connection":   {http.MethodPost, "/api/v1/apps/web/connections", `{"database":"orders","env_var":"%s"}`},
		"attachment":   {http.MethodPut, "/api/v1/apps/web/database", `{"database_name":"orders","env_var":"%s"}`},
		"connect app":  {http.MethodPost, "/api/v1/databases/orders/links", `{"app":"web","env_var":"%s"}`},
		"replace link": {http.MethodPost, "/api/v1/databases/orders/links", `{"app":"web","env_var":"%s","field":"url","replaces":"old"}`},
	} {
		for _, c := range []struct {
			key       string
			abilities []string
			refused   bool
		}{{"NODE_OPTIONS", writer, true}, {"ORDERS_URL", writer, false}, {"NODE_OPTIONS", []string{AbilityRoot}, false}} {
			t.Run(name+" "+c.key+" "+c.abilities[0], func(t *testing.T) {
				rt, db := newTestRouter(t)
				ctx := context.Background()
				token := bindMountApp(t, db, c.abilities)
				for _, d := range []string{"orders", "old"} {
					if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: d, Engine: "postgres", Version: "16"}); err != nil {
						t.Fatalf("seed database: %v", err)
					}
				}
				if strings.Contains(tc.body, "replaces") {
					if err := db.SetServiceDatabaseEnvVar(ctx, "web", c.key, &store.DatabaseEnvRef{Database: "old", Field: "url"}); err != nil {
						t.Fatalf("seed link: %v", err)
					}
				}
				before, err := db.GetDesiredService(ctx, "web")
				if err != nil {
					t.Fatalf("load web: %v", err)
				}

				rec := serve(rt, bearerRequest(tc.method, tc.path, fmt.Sprintf(tc.body, c.key), token))
				if c.refused != (rec.Code == http.StatusForbidden) || (!c.refused && rec.Code != http.StatusOK) {
					t.Fatalf("status = %d, want refused %v, body = %s", rec.Code, c.refused, rec.Body.String())
				}
				after, err := db.GetDesiredService(ctx, "web")
				if err != nil {
					t.Fatalf("reload web: %v", err)
				}
				if c.refused && (after.DatabaseAttachment != nil || after.DatabaseEnv[c.key] != before.DatabaseEnv[c.key]) {
					t.Fatalf("a refused link was saved: %+v, %+v", after.DatabaseEnv, after.DatabaseAttachment)
				}
			})
		}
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

func TestRestoreBindMountApp_JoiningRunKeysNeedsRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		key       string
		want      int
	}{
		"writer beside run keys": {[]string{AbilityRead, AbilityWrite}, "NODE_OPTIONS", http.StatusForbidden},
		"writer beside plain":    {[]string{AbilityRead, AbilityWrite}, "LOG_LEVEL", http.StatusOK},
		"root beside run keys":   {[]string{AbilityRoot}, "NODE_OPTIONS", http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := context.Background()
			token := seedMountedProjectApp(t, db, tc.abilities)
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatalf("load web: %v", err)
			}
			snap, err := json.Marshal(svc)
			if err != nil {
				t.Fatalf("snapshot: %v", err)
			}
			e := store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: string(snap), DeletedAt: time.Now()}
			if err := db.AddRecentlyDeleted(ctx, e); err != nil {
				t.Fatalf("park: %v", err)
			}
			if err := db.DeleteDesiredService(ctx, "web"); err != nil {
				t.Fatalf("delete: %v", err)
			}
			if err := db.SetProjectEnvVars(ctx, "proj_s", map[string]string{tc.key: "x"}); err != nil {
				t.Fatalf("seed env: %v", err)
			}

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/recently-deleted/app/web/restore", `{"confirm":"web"}`, token))
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.want, rec.Body.String())
			}
			// A parked restore is rechecked against its requester when it is approved.
			if tc.want == http.StatusOK {
				if err := db.DeleteDesiredService(ctx, "web"); err != nil {
					t.Fatalf("delete again: %v", err)
				}
			}
			if err := db.AddRecentlyDeleted(ctx, e); err != nil {
				t.Fatalf("park again: %v", err)
			}
			target, err := rt.approvalTarget(ctx, store.DeployApprovalActionRestoreApp, "web")
			if err != nil {
				t.Fatalf("restore target: %v", err)
			}
			_, err = rt.applyRiskyApproval(ctx, store.DeployApproval{ServiceName: "web", Action: store.DeployApprovalActionRestoreApp, RequestedByType: store.PrincipalTypeToken, RequestedBy: "bm", HeldState: target})
			var refused *deployApprovalDecisionError
			if tc.want == http.StatusOK && err != nil {
				t.Fatalf("approved restore: %v", err)
			}
			if tc.want == http.StatusForbidden && (!errors.As(err, &refused) || !strings.Contains(refused.Error(), msgBindMountRun)) {
				t.Fatalf("approved restore = %v, want the host mount refusal", err)
			}
		})
	}
}
