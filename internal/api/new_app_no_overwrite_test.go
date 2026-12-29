package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestComposeNewServiceNeverTakesForeignApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "foo-bar", Image: "foreign:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/foo/compose", "services:\n  bar:\n    image: x:1\n"))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/foo/compose", ""))
	got, err := db.GetDesiredService(ctx, "foo-bar")
	if err != nil || got.Image != "foreign:1" {
		t.Fatalf("foreign app = %+v, %v, want it untouched after compose down", got, err)
	}
}

func TestRestoreKeepsAppThatTookTheName(t *testing.T) {
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(mgr))
	ctx := context.Background()
	snap := `{"Name":"web","Image":"old:1","Port":80}`
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "web", Snapshot: snap}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "new:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SetValue(ctx, "web", "KEEP", "live"); err != nil {
		t.Fatal(err)
	}
	e, err := db.GetRecentlyDeleted(ctx, store.RecentlyDeletedApp, "web")
	if err != nil {
		t.Fatal(err)
	}
	err = rt.restoreDeletedApp(ctx, e, nil)
	var conflict errRestoreConflict
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "web") {
		t.Fatalf("restore = %v, want a restore conflict", err)
	}
	got, gerr := db.GetDesiredService(ctx, "web")
	if gerr != nil || got.Image != "new:1" {
		t.Fatalf("row = %+v, %v, want the live app kept", got, gerr)
	}
	if v, serr := mgr.Resolve(ctx, "web", "KEEP"); serr != nil || v != "live" {
		t.Fatalf("live app secret = %q, %v, want it kept", v, serr)
	}
}

func TestEnvironmentCloneSkipsLiveCanary(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneFixture(t, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web--canary", Image: "levelrail/web:8", Port: 80, ProjectID: "proj_1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web--canary", "env_src"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_src/clone", `{"new_environment_name":"staging-eu"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web--canary-staging-eu"); err == nil {
		t.Fatal("canary clone was cloned")
	}
}
