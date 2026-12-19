package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// cloneConsentRouter wires a real secrets manager and one source secret,
// plus two bearer tokens that differ only in read:sensitive.
func cloneConsentRouter(t *testing.T) (*Router, *secrets.Manager, string, string) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	manager := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(manager))
	seedCloneFixture(t, db)
	ctx := context.Background()
	if err := manager.SetValueGuarded(ctx, "web", "API_KEY", "sk-source-value", false); err != nil {
		t.Fatalf("seed source secret: %v", err)
	}
	mint := func(id, plain string, abilities []string) {
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken(plain), Abilities: abilities}); err != nil {
			t.Fatalf("seed token: %v", err)
		}
	}
	mint("tok_plain", "clone-consent-plain", []string{AbilityRead, AbilityDeploy})
	mint("tok_sens", "clone-consent-sens", []string{AbilityRead, AbilityReadSensitive, AbilityDeploy})
	return rt, manager, "clone-consent-plain", "clone-consent-sens"
}

func postCloneBearer(rt *Router, token, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/environments/env_src/clone", body, token))
	return rec
}

func TestEnvironmentClone_SecretsOnlyWithConsentAndPermission(t *testing.T) {
	t.Run("no consent leaves the key declared but empty", func(t *testing.T) {
		rt, manager, plain, _ := cloneConsentRouter(t)
		rec := postCloneBearer(rt, plain, `{"new_environment_name":"preview-feat-x"}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if v, err := manager.Resolve(context.Background(), "web-preview-feat-x", "API_KEY"); err == nil && v != "" {
			t.Fatal("secret value was copied without consent")
		}
	})
	t.Run("consent without read:sensitive is refused and creates nothing", func(t *testing.T) {
		rt, _, plain, _ := cloneConsentRouter(t)
		rec := postCloneBearer(rt, plain, `{"new_environment_name":"preview-feat-y","copy_secret_values":true}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
		}
		envs, err := rt.environments.ListEnvironmentsByProject(context.Background(), "proj_1")
		if err != nil {
			t.Fatalf("list environments: %v", err)
		}
		for _, e := range envs {
			if e.Name == "preview-feat-y" {
				t.Fatal("refused clone left an environment behind")
			}
		}
	})
	t.Run("consent with read:sensitive copies the value", func(t *testing.T) {
		rt, manager, _, sens := cloneConsentRouter(t)
		rec := postCloneBearer(rt, sens, `{"new_environment_name":"preview-feat-z","copy_secret_values":true}`)
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		v, err := manager.Resolve(context.Background(), "web-preview-feat-z", "API_KEY")
		if err != nil || v != "sk-source-value" {
			t.Fatalf("cloned secret not copied: err=%v", err)
		}
	})
}
