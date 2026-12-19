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

func TestCascadeKeepsProtectedAndHeldApps(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCascade(t, db)
	ctx := context.Background()
	if err := db.SetAppProtection(ctx, "web", "keep", "test"); err != nil {
		t.Fatal(err)
	}
	// worker sits in env_1, which opts into the approval hold but is not protected.
	enableRiskyProjects(t, rt, `["proj_1"]`)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/projects/proj_1?cascade=true", ""))
	if rec.Code != http.StatusMultiStatus {
		t.Fatalf("status = %d, want 207, body = %s", rec.Code, rec.Body.String())
	}
	var resp cascadeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Failed) != 2 || len(resp.DeletedApps) != 0 {
		t.Fatalf("failed = %+v, deleted = %v, want both apps failed and none deleted", resp.Failed, resp.DeletedApps)
	}
	for _, n := range []string{"web", "worker"} {
		if _, err := db.GetDesiredService(ctx, n); err != nil {
			t.Fatalf("app %q was deleted: %v", n, err)
		}
	}
	if _, err := db.GetProject(ctx, "proj_1"); err != nil {
		t.Fatalf("parent project was deleted despite skipped apps: %v", err)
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
