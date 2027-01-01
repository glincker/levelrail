package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

var errGuardRead = errors.New("read failed")

type teamReadFails struct{ *store.DB }

func (teamReadFails) TeamOfProject(context.Context, string) (string, error) { return "", errGuardRead }

func TestDeleteProjectRefusedWhenTeamUnreadable(t *testing.T) {
	rt, db := newTestRouter(t)
	if err := db.SaveProject(context.Background(), store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rt.policies = teamReadFails{db}
	ctx := context.WithValue(context.Background(), teamScopeKey{}, &teamScope{})
	req := httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/v1/projects/proj_1", nil)
	req.SetPathValue("id", "proj_1")
	rec := httptest.NewRecorder()
	rt.handleDeleteProject(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500; %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetProject(context.Background(), "proj_1"); err != nil {
		t.Errorf("project gone: %v", err)
	}
}

type envReadFails struct {
	*store.DB
	get, def error
}

func (f envReadFails) GetEnvironment(ctx context.Context, id string) (store.Environment, error) {
	if f.get != nil {
		return store.Environment{}, f.get
	}
	return f.DB.GetEnvironment(ctx, id)
}

func (f envReadFails) DefaultEnvironmentID(ctx context.Context, id string) (string, error) {
	if f.def != nil {
		return "", f.def
	}
	return f.DB.DefaultEnvironmentID(ctx, id)
}

func TestDeleteEnvironmentKeptOnReadError(t *testing.T) {
	for name, fail := range map[string]envReadFails{"get": {get: errGuardRead}, "default": {def: errGuardRead}} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := context.Background()
			if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveDefaultEnvironment(ctx, store.Environment{ID: "env_d", ProjectID: "proj_1", Name: "production", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			fail.DB = db
			rt.environments = fail
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/environments/env_d", nil)
			req.SetPathValue("id", "env_d")
			rec := httptest.NewRecorder()
			rt.handleDeleteEnvironment(rec, req)
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500; %s", rec.Code, rec.Body.String())
			}
			if _, err := db.GetEnvironment(ctx, "env_d"); err != nil {
				t.Errorf("environment gone: %v", err)
			}
		})
	}
}

type teardownListFails struct{ *store.DB }

func (teardownListFails) ListPendingTeardowns(context.Context) ([]store.PendingTeardown, error) {
	return nil, errGuardRead
}

func TestInstallTemplateWaitsWhenTeardownsUnreadable(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	cookie := loginTestSession(t, rt, db)
	rt.apps = teardownListFails{db}
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/wikijs/install", `{"name":"wiki"}`, http.StatusInternalServerError)
	if _, err := db.GetDesiredService(context.Background(), "wiki-wiki"); err == nil {
		t.Error("the template was installed")
	}
}

type appListFails struct{ *store.DB }

func (appListFails) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return nil, errGuardRead
}

func TestWWWApplyWritesNothingWhenOwnerUnreadable(t *testing.T) {
	mgr := &fakeDNSManager{}
	rt, cookie := wwwApplyRouter(t, mgr)
	db, ok := rt.apps.(*store.DB)
	if !ok {
		t.Fatal("apps store is not *store.DB")
	}
	rt.apps = appListFails{db}
	if code, _ := wwwApplyCall(t, rt, cookie, `{"mode":"both","confirm":true}`); code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", code)
	}
	if len(mgr.recs) != 0 {
		t.Errorf("DNS was written: %+v", mgr.recs)
	}
}

type secretKeyListFails struct{ *store.DB }

func (secretKeyListFails) ListProjectSecretEnvKeys(context.Context, string) ([]string, error) {
	return nil, errGuardRead
}

func TestNextjsActionsKeySkippedWhenSharedKeysUnreadable(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "p", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "web")
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	svc.ProjectID = "proj_1"
	m := &memNextSecrets{vals: map[string]string{}}
	rt.secrets, rt.projects, rt.apps = m, secretKeyListFails{db}, projectApp{db, *svc}
	req := &deploy.Request{SourceDir: nextSource(t, "next")}
	rt.ensureNextActionsKey(ctx, req, "web", "Next.js")
	if len(m.vals) != 0 || len(req.Service.Env) != 0 {
		t.Errorf("wrote %d secrets, env %v; want none", len(m.vals), req.Service.Env)
	}
}

type projectApp struct {
	*store.DB
	svc store.DesiredService
}

func (p projectApp) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return &p.svc, nil
}
