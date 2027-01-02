package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type unsavableEnvSettings struct{ appEnvSettingsStore }

func (unsavableEnvSettings) SaveAppEnvSettings(context.Context, store.AppEnvSettings) error {
	return errors.New("store down")
}

var envSettingsFailures = []struct {
	name string
	wrap func(appEnvSettingsStore) appEnvSettingsStore
}{
	{"read fails", func(s appEnvSettingsStore) appEnvSettingsStore { return failingEnvSettings{s} }},
	{"save fails", func(s appEnvSettingsStore) appEnvSettingsStore { return unsavableEnvSettings{s} }},
}

// An unprotected clone would let anyone reveal values the source locks.
func TestCloneApp_EnvProtectionFailureRemovesClone(t *testing.T) {
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, manager := newCloneSecretsRouter(t)
			cookie := loginTestSession(t, rt, db)
			ctx := t.Context()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80, SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}}}); err != nil {
				t.Fatal(err)
			}
			if err := manager.SetValue(ctx, "web", "API_KEY", "example"); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveAppEnvSettings(ctx, store.AppEnvSettings{AppName: "web", SecretsWriteOnly: true}); err != nil {
				t.Fatal(err)
			}
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/clone", `{"new_name":"web2","copy_secrets":true}`))
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d body=%s, want 500", rec.Code, rec.Body.String())
			}
			if _, err := db.GetDesiredService(ctx, "web2"); !errors.Is(err, store.ErrServiceNotFound) {
				t.Fatalf("clone still exists: err = %v", err)
			}
			if keys, err := manager.ListKeys(ctx, "web2"); err != nil || len(keys) != 0 {
				t.Fatalf("clone secrets = %v err = %v, want none", keys, err)
			}
		})
	}
}

// failingCloneSteps refuses database links, and the failLoadAt-th read of copy-web.
type failingCloneSteps struct {
	AppStore
	failLoadAt, loads int
}

func (s *failingCloneSteps) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	if name == "copy-web" {
		if s.loads++; s.loads == s.failLoadAt {
			return nil, errors.New("store down")
		}
	}
	return s.AppStore.GetDesiredService(ctx, name)
}

// ServiceInstanceID keeps the inner store's identity visible to the rollback.
func (s *failingCloneSteps) ServiceInstanceID(ctx context.Context, name string) (string, error) {
	return s.AppStore.(serviceIdentity).ServiceInstanceID(ctx, name)
}

func (*failingCloneSteps) SetServiceDatabaseEnvVar(context.Context, string, string, *store.DatabaseEnvRef) error {
	return errors.New("store down")
}

type unresolvableSecrets struct{ SecretSetter }

func (unresolvableSecrets) Resolve(context.Context, string, string) (string, error) {
	return "", errors.New("store down")
}

func TestFinishComposeClone_EnvProtection(t *testing.T) {
	setup := func(t *testing.T) (*Router, *store.DB, composeCloneSource) {
		t.Helper()
		rt, db, manager := newCloneSecretsRouter(t)
		ctx := t.Context()
		for _, id := range []string{"shop", "copy"} {
			if err := db.SaveApp(ctx, store.App{ID: id, Name: id, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
			for _, svc := range []string{"api", "web"} {
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: id + "-" + svc, AppID: id, Image: "img:1", Port: 80}); err != nil {
					t.Fatal(err)
				}
			}
		}
		// Only the second member is protected, so the first one was already handled when it fails.
		if err := db.SaveAppEnvSettings(ctx, store.AppEnvSettings{AppName: "shop-web", SensitiveOverrides: map[string]bool{"MODE": true}, SecretsWriteOnly: true}); err != nil {
			t.Fatal(err)
		}
		if err := manager.SetValue(ctx, "copy", "compose_password_db", "example"); err != nil {
			t.Fatal(err)
		}
		members, err := db.ListServicesByApp(ctx, "shop")
		if err != nil {
			t.Fatal(err)
		}
		const file = "services:\n  api:\n    image: img:1\n  web:\n    image: img:1\n"
		return rt, db, composeCloneSource{rev: store.ComposeRevision{Compose: file}, members: members}
	}
	finishWith := func(t *testing.T, rt *Router, src composeCloneSource, body composeCloneRequest) (bool, int) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/compose/clone", nil)
		if src.made == nil {
			var err error
			if src.made, err = rt.composeCloneTargets(t.Context(), "copy"); err != nil {
				t.Fatal(err)
			}
		}
		ok := rt.finishComposeClone(rec, req, "shop", body, src)
		return ok, rec.Code
	}
	finish := func(t *testing.T, rt *Router, src composeCloneSource) (bool, int) {
		t.Helper()
		return finishWith(t, rt, src, composeCloneRequest{NewName: "copy", CopySecrets: true})
	}

	t.Run("protection is carried", func(t *testing.T) {
		rt, db, src := setup(t)
		if ok, code := finish(t, rt, src); !ok {
			t.Fatalf("finish failed with status %d", code)
		}
		got, err := db.GetAppEnvSettings(t.Context(), "copy-web")
		if err != nil || !got.SecretsWriteOnly || !got.SensitiveOverrides["MODE"] {
			t.Fatalf("copy settings = %+v err = %v", got, err)
		}
	})
	t.Run("protection is carried without secrets", func(t *testing.T) {
		rt, db, src := setup(t)
		if ok, code := finishWith(t, rt, src, composeCloneRequest{NewName: "copy"}); !ok {
			t.Fatalf("finish failed with status %d", code)
		}
		got, err := db.GetAppEnvSettings(t.Context(), "copy-web")
		if err != nil || !got.SecretsWriteOnly || !got.SensitiveOverrides["MODE"] {
			t.Fatalf("copy settings = %+v err = %v", got, err)
		}
	})
	t.Run("rollback keeps a service created again since", func(t *testing.T) {
		rt, db, src := setup(t)
		var err error
		if src.made, err = rt.composeCloneTargets(t.Context(), "copy"); err != nil {
			t.Fatal(err)
		}
		if _, err := rt.deleteApp(t.Context(), "copy-web"); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "copy-web", AppID: "copy", Image: "img:2", Port: 80}); err != nil {
			t.Fatal(err)
		}
		src.rev.Compose = "services: ["
		if ok, code := finish(t, rt, src); ok || code != http.StatusInternalServerError {
			t.Fatalf("ok = %v status = %d, want a 500", ok, code)
		}
		left, err := db.ListServicesByApp(t.Context(), "copy")
		if err != nil || len(left) != 1 || left[0].Name != "copy-web" {
			t.Fatalf("copy members = %+v err = %v, want only the new copy-web", left, err)
		}
		if keys, err := rt.secrets.ListKeys(t.Context(), "copy"); err != nil || len(keys) == 0 {
			t.Fatalf("stack secrets = %v err = %v, want them kept", keys, err)
		}
	})
	stepFailures := []struct {
		name string
		body composeCloneRequest
		prep func(*Router, *composeCloneSource)
		code int
		left int
	}{
		{"unreadable compose file", composeCloneRequest{}, func(_ *Router, src *composeCloneSource) {
			src.rev.Compose = "services: ["
		}, http.StatusInternalServerError, 0},
		{"load copy fails", composeCloneRequest{}, func(rt *Router, _ *composeCloneSource) {
			// protectComposeClone loads the same copy first, so only the second read fails.
			rt.apps = &failingCloneSteps{AppStore: rt.apps, failLoadAt: 2}
		}, http.StatusInternalServerError, 0},
		{"copy secrets fails", composeCloneRequest{CopySecrets: true}, func(rt *Router, src *composeCloneSource) {
			rt.secrets = unresolvableSecrets{rt.secrets}
			src.members[1].SecretEnv = []store.SecretEnvRef{{Name: "API_KEY"}}
		}, http.StatusInternalServerError, 0},
		{"relink fails before any data is copied", composeCloneRequest{RelinkDatabases: true, CopyData: true}, func(rt *Router, src *composeCloneSource) {
			rt.apps = &failingCloneSteps{AppStore: rt.apps}
			src.members[0].Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
			src.members[1].DatabaseEnv = map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "main", Field: "url"}}
		}, http.StatusInternalServerError, 0},
		{"copy data failure keeps the stopped stack", composeCloneRequest{CopyData: true}, func(_ *Router, src *composeCloneSource) {
			src.members[0].Volumes = []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}
		}, http.StatusConflict, 2},
	}
	for _, tt := range stepFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, src := setup(t)
			tt.prep(rt, &src)
			tt.body.NewName = "copy"
			if ok, code := finishWith(t, rt, src, tt.body); ok || code != tt.code {
				t.Fatalf("ok = %v status = %d, want %d", ok, code, tt.code)
			}
			if left, err := db.ListServicesByApp(t.Context(), "copy"); err != nil || len(left) != tt.left {
				t.Fatalf("copy members = %d err = %v, want %d", len(left), err, tt.left)
			}
			if kept, err := db.ListServicesByApp(t.Context(), "shop"); err != nil || len(kept) != 2 {
				t.Fatalf("source members = %d err = %v, want 2", len(kept), err)
			}
		})
	}
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, src := setup(t)
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)
			if ok, code := finish(t, rt, src); ok || code != http.StatusInternalServerError {
				t.Fatalf("ok = %v status = %d, want a 500", ok, code)
			}
			if left, err := db.ListServicesByApp(t.Context(), "copy"); err != nil || len(left) != 0 {
				t.Fatalf("copy members = %v err = %v, want none", left, err)
			}
			if keys, err := rt.secrets.ListKeys(t.Context(), "copy"); err != nil || len(keys) != 0 {
				t.Fatalf("copy secrets = %v err = %v, want none", keys, err)
			}
			if kept, err := db.ListServicesByApp(t.Context(), "shop"); err != nil || len(kept) != 2 {
				t.Fatalf("source members = %d err = %v, want 2", len(kept), err)
			}
		})
	}
}
