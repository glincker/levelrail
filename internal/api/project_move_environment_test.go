package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSetAppProject_LeavesOldProjectEnvironment(t *testing.T) {
	useGlobalEnvironments(t)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if err := db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []store.Environment{
		{ID: "own", ProjectID: "p1", Name: "stage"},
		{ID: "locked", ProjectID: "p1", Name: "live", Protected: true},
	} {
		e.CreatedAt = "2026-10-01T00:00:00Z"
		if err := db.SaveEnvironment(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		app, env string
		code     int
		wantEnv  string
	}{
		{"plain", "own", http.StatusOK, ""},
		{"global", "env_dev", http.StatusOK, "env_dev"},
		{"guarded", "locked", http.StatusConflict, "locked"},
	}
	for _, c := range cases {
		seedScheduledTaskApp(t, db, c.app)
		if err := db.UpdateServiceProject(ctx, c.app, "p1"); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, c.app, c.env); err != nil {
			t.Fatal(err)
		}
		rec := envReq(rt, cookie, http.MethodPut, "/api/v1/apps/"+c.app+"/project", `{"project_id":"p2"}`)
		if rec.Code != c.code {
			t.Fatalf("%s: move = %d: %s", c.app, rec.Code, rec.Body.String())
		}
		svc, err := db.GetDesiredService(ctx, c.app)
		if err != nil {
			t.Fatal(err)
		}
		if svc.EnvironmentID != c.wantEnv {
			t.Errorf("%s: environment = %q, want %q", c.app, svc.EnvironmentID, c.wantEnv)
		}
	}
}

type failingProjectApps struct{ AppStore }

func (failingProjectApps) UpdateServiceProject(context.Context, string, string) error {
	return errors.New("write failed")
}

func TestSetAppProject_FreezeAndRetry(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, nil)
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if err := db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "own", ProjectID: "p1", Name: "stage", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "own"); err != nil {
		t.Fatal(err)
	}
	move := func() int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/project", `{"project_id":"p2"}`)).Code
	}
	check := func(project, env string) {
		t.Helper()
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		if svc.ProjectID != project || svc.EnvironmentID != env {
			t.Errorf("project, environment = %q, %q, want %q, %q", svc.ProjectID, svc.EnvironmentID, project, env)
		}
	}

	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen()))
	if put.Code != http.StatusOK {
		t.Fatalf("freeze = %d %s", put.Code, put.Body.String())
	}
	if code := move(); code != http.StatusLocked {
		t.Fatalf("frozen move = %d", code)
	}
	check("p1", "own")

	if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", `{"windows":[]}`)); rec.Code != http.StatusOK {
		t.Fatalf("unfreeze = %d %s", rec.Code, rec.Body.String())
	}
	apps := rt.apps
	rt.apps = failingProjectApps{apps}
	if code := move(); code != http.StatusInternalServerError {
		t.Fatalf("failed write = %d", code)
	}
	check("p1", "")
	rt.apps = apps
	if code := move(); code != http.StatusOK {
		t.Fatalf("retry = %d", code)
	}
	check("p2", "")
}
