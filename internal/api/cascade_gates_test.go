package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestProtectedEnvironmentDeleteNeedsSensitive(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedCascade(t, db)
	ctx := context.Background()
	if err := db.SetEnvironmentProtected(ctx, "env_1", true); err != nil {
		t.Fatal(err)
	}
	const plaintext = "write-scoped-token-env-delete" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_write_env", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/environments/env_1", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), AbilityWriteSensitive) {
		t.Fatalf("write-only delete = %d %s, want 403 naming %s", rec.Code, rec.Body.String(), AbilityWriteSensitive)
	}
	if _, err := db.GetEnvironment(ctx, "env_1"); err != nil {
		t.Fatalf("protected environment was deleted: %v", err)
	}
}

// cascadeDelete runs a cascading delete and decodes the partial result.
func cascadeDelete(t *testing.T, rt *Router, req *http.Request) cascadeResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want 207, body = %s", rec.Code, rec.Body.String())
	}
	var resp cascadeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func wantAppsKept(t *testing.T, db *store.DB, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := db.GetDesiredService(context.Background(), n); err != nil {
			t.Fatalf("app %q was deleted: %v", n, err)
		}
	}
}

func TestCascadeKeepsProtectedApp(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCascade(t, db)
	if err := db.SetAppProtection(context.Background(), "web", "keep", "test"); err != nil {
		t.Fatal(err)
	}
	resp := cascadeDelete(t, rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/projects/proj_1?cascade=true", ""))
	if len(resp.Failed) != 1 || resp.Failed[0].Name != "web" {
		t.Fatalf("failed = %+v, want only the protected app", resp.Failed)
	}
	wantAppsKept(t, db, "web")
	if _, err := db.GetProject(context.Background(), "proj_1"); err != nil {
		t.Fatalf("parent project was deleted despite a skipped app: %v", err)
	}
}

func TestEnvironmentCascadeKeepsHeldAndDeniedApps(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCascade(t, db)
	enableRiskyProjects(t, rt, `["proj_1"]`)
	resp := cascadeDelete(t, rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/environments/env_1?cascade=true", ""))
	if len(resp.Failed) != 1 || resp.Failed[0].Name != "worker" || len(resp.DeletedApps) != 0 {
		t.Fatalf("failed = %+v, deleted = %v, want the held app kept", resp.Failed, resp.DeletedApps)
	}
	wantAppsKept(t, db, "worker")
	if _, err := db.GetEnvironment(context.Background(), "env_1"); err != nil {
		t.Fatalf("environment was deleted despite a held app: %v", err)
	}
}

func TestCascadeKeepsAppDeniedByPolicy(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedCascade(t, db)
	denyTokenFor(t, db, AbilityWrite, "app:worker")
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/environments/env_1?cascade=true", nil)
	req.Header.Set("Authorization", "Bearer tok-ws")
	resp := cascadeDelete(t, rt, req)
	if len(resp.Failed) != 1 || resp.Failed[0].Name != "worker" {
		t.Fatalf("failed = %+v, want the denied app kept", resp.Failed)
	}
	wantAppsKept(t, db, "worker")
}

func TestProjectDeleteUnderApprovalHoldRefused(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCascade(t, db)
	enableRiskyProjects(t, rt, `["proj_1"]`)
	for _, target := range []string{"/api/v1/projects/proj_1", "/api/v1/projects/proj_1?cascade=true"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, target, ""))
		if rec.Code != http.StatusConflict {
			t.Fatalf("DELETE %s = %d, want 409, body = %s", target, rec.Code, rec.Body.String())
		}
	}
	if _, err := db.GetProject(context.Background(), "proj_1"); err != nil {
		t.Fatalf("project was deleted under the hold: %v", err)
	}
}

func TestPlainProjectDeleteWithProtectedEnvironmentNeedsSensitive(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedCascade(t, db)
	ctx := context.Background()
	if err := db.SetEnvironmentProtected(ctx, "env_1", true); err != nil {
		t.Fatal(err)
	}
	const plaintext = "write-scoped-token-proj-delete" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_write_proj", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/proj_1", nil)
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("write-only project delete = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if _, err := db.GetEnvironment(ctx, "env_1"); err != nil {
		t.Fatalf("protected environment vanished with its project: %v", err)
	}
	cookie := loginTestSession(t, rt, db)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/projects/proj_1", ""))
	if rec.Code >= 300 {
		t.Fatalf("write:sensitive project delete = %d %s, want success", rec.Code, rec.Body.String())
	}
}

func TestComposeDownRefusedUnderApprovalHold(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/stack/compose", stackV1, http.StatusOK)
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "saas", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "staging"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "stack-db", "env_1"); err != nil {
		t.Fatal(err)
	}
	enableRiskyProjects(t, rt, `["proj_1"]`)

	composeDo(t, rt, cookie, http.MethodDelete, "/api/v1/apps/stack/compose", "", http.StatusConflict)
	if _, err := db.GetDesiredService(ctx, "stack-db"); err != nil {
		t.Fatalf("stack member was removed under hold: %v", err)
	}
}
