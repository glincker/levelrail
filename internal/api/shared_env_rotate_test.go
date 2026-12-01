package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRotateProjectSharedSecretRestartsConsumersAndHidesValue(t *testing.T) {
	rt, db, mgr, cookie := newRotationRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "api")
	seedApp(t, db, "stray")
	for _, n := range []string{"web", "api"} {
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/DB_PASS", `{"value":"first-value"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/projects/proj_1/env/secrets/DB_PASS/rotate"
	if rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/env/secrets/NOPE/rotate", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing key = %d", rec.Code)
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_missing/env/secrets/DB_PASS/rotate", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing project = %d", rec.Code)
	}
	before := map[string]string{}
	for _, n := range []string{"web", "api", "stray"} {
		svc, _ := db.GetDesiredService(ctx, n)
		before[n] = svc.RestartNonce
	}
	rec := rotationDo(t, rt, cookie, http.MethodPost, path, `{"value":"second-value"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "first-value") || strings.Contains(rec.Body.String(), "second-value") {
		t.Fatal("response leaked a value")
	}
	if v, _ := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_1"), "DB_PASS"); v != "second-value" {
		t.Fatalf("stored value = %q", v)
	}
	for n, want := range map[string]bool{"web": true, "api": true, "stray": false} {
		svc, _ := db.GetDesiredService(ctx, n)
		if (svc.RestartNonce != before[n]) != want {
			t.Fatalf("app %s restarted = %v, want %v", n, !want, want)
		}
	}
}
