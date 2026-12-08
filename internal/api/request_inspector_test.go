package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reqinspect"
	"github.com/glincker/levelrail/internal/store"
)

func TestRequestInspector_Authz(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	seedApp(t, db, "inspect-web")
	const base = "/api/v1/apps/inspect-web/request-capture"
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, base},
		{http.MethodPost, base},
		{http.MethodDelete, base},
		{http.MethodGet, base + "/requests/1"},
		{http.MethodPost, base + "/requests/1/replay"},
	})

	// Plain read and write tokens must not reach captured traffic or act on it.
	const plaintext = "plain-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_plain", Name: "plain", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRead, AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []routeCase{
		{http.MethodGet, base},
		{http.MethodPost, base},
		{http.MethodDelete, base},
		{http.MethodGet, base + "/requests/1"},
		{http.MethodPost, base + "/requests/1/replay"},
	} {
		req := httptest.NewRequest(c.method, c.target, nil)
		req.Header.Set("Authorization", "Bearer "+plaintext)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s with a plain token = %d, want 403", c.method, c.target, rec.Code)
		}
	}

	cookie := loginTestSession(t, rt, db)
	t.Cleanup(func() { reqinspect.Default().Stop("inspect-web") })
	steps := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, base, "", http.StatusOK},
		{http.MethodPost, base, `{"duration_seconds":999999}`, http.StatusBadRequest},
		{http.MethodGet, base, "", http.StatusOK},
		{http.MethodGet, base + "/requests/999999", "", http.StatusNotFound},
		{http.MethodPost, base + "/requests/999999/replay", "", http.StatusNotFound},
		{http.MethodDelete, base, "", http.StatusOK},
		{http.MethodGet, "/api/v1/apps/nope/request-capture", "", http.StatusNotFound},
	}
	for _, s := range steps {
		if rec := doPolicy(t, rt, cookie, s.method, s.path, s.body); rec.Code != s.want {
			t.Fatalf("%s %s = %d, want %d: %s", s.method, s.path, rec.Code, s.want, rec.Body.String())
		}
	}
}

func TestRequestInspector_DeleteForgetsTheCapture(t *testing.T) {
	db := openTestDB(t)
	NewRouter(discardLogger(), testBrand(), db).Handler()
	ctx := context.Background()
	inspect := reqinspect.Default()
	const name = "recreated-app"
	seedApp(t, db, name)
	t.Cleanup(func() { inspect.Stop(name) })
	gen := inspect.Generation(name)
	if _, err := inspect.Start(ctx, name, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(ctx, name); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, name)
	if st := inspect.Status(ctx, name); st.Active {
		t.Fatalf("new app inherited the capture: %+v", st)
	}
	// A start that checked the old app before the delete must not open one for the new app.
	if _, err := inspect.StartIfCurrent(ctx, name, time.Minute, gen); !errors.Is(err, reqinspect.ErrGone) {
		t.Fatalf("stale start = %v", err)
	}
}
