package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleEnvironmentClone_CopyDomainsRewritten(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneFixture(t, db)
	ctx := context.Background()

	if _, _, err := db.EditServiceEnvironmentDomains(ctx, "web", "env_uat", func([]string) ([]string, error) {
		return []string{"uat.example.com"}, nil
	}); err != nil {
		t.Fatal(err)
	}

	body := `{"new_environment_name":"eu","copy_domains":true,"domain_rewrite":{"find":"example.com","replace":"eu.example.com"}}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_src/clone", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}

	var cloneName string
	apps, err := db.ListDesiredServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range apps {
		if a.Name != "web" && a.Name != "worker" && len(a.Domains) > 0 {
			cloneName = a.Name
		}
	}
	if cloneName == "" {
		t.Fatal("no cloned app with domains found")
	}
	cloned, _ := db.GetDesiredService(ctx, cloneName)
	if !slices.Equal(cloned.Domains, []string{"web-staging.eu.example.com"}) {
		t.Fatalf("cloned default domains = %v", cloned.Domains)
	}
	sets, err := db.ListServiceEnvironmentDomains(ctx, cloneName)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sets["env_uat"], []string{"uat.eu.example.com"}) {
		t.Fatalf("cloned uat set = %v", sets["env_uat"])
	}
}

func TestHandleEnvironmentClone_CopyDomainsNeedsRewrite(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedCloneFixture(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_src/clone", `{"new_environment_name":"eu","copy_domains":true}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
}

type namespaceRecorder struct {
	*secrets.Manager
	namespaces map[string]bool
}

func (n namespaceRecorder) SetValueGuarded(ctx context.Context, service, key, value string, overwrite bool) error {
	n.namespaces[service] = true
	return n.Manager.SetValueGuarded(ctx, service, key, value, overwrite)
}

func TestHandleEnvironmentClone_DomainSetFailureRollsBackEverything(t *testing.T) {
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	manager := namespaceRecorder{Manager: secrets.NewManager(db, mk), namespaces: map[string]bool{}}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(manager))
	cookie := loginTestSession(t, rt, db)
	seedCloneFixture(t, db)
	ctx := context.Background()
	if err := manager.SetValueGuarded(ctx, "web", "API_KEY", "source-value", false); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetValueGuarded(ctx, store.EnvironmentEnvSecretsKey("env_src"), "SHARED_TOKEN", "shared-value", false); err != nil {
		t.Fatal(err)
	}
	// The second app fails while its other environment's domains are copied, after both apps are saved.
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "prod", CreatedAt: "2026-09-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.EditServiceEnvironmentDomains(ctx, "worker", "env_prod", func([]string) ([]string, error) {
		return []string{"worker.example.com"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "holder", Image: "nginx:1", Port: 80, Domains: []string{"worker.eu.example.com"}}); err != nil {
		t.Fatal(err)
	}
	apps, err := db.ListDesiredServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	envs, err := db.ListEnvironmentsByProject(ctx, "proj_1")
	if err != nil {
		t.Fatal(err)
	}

	clear(manager.namespaces)
	body := `{"new_environment_name":"eu","copy_secret_values":true,"copy_domains":true,"domain_rewrite":{"find":"example.com","replace":"eu.example.com"}}`
	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", body); rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if after, _ := db.ListDesiredServices(ctx); len(after) != len(apps) {
		t.Errorf("apps %d -> %d, the failed clone must remove its own", len(apps), len(after))
	}
	if after, _ := db.ListEnvironmentsByProject(ctx, "proj_1"); len(after) != len(envs) {
		t.Errorf("environments %d -> %d, the failed clone must remove its own", len(envs), len(after))
	}
	for _, name := range []string{"web-eu", "worker-eu"} {
		if _, err := db.GetAppByName(ctx, name); !errors.Is(err, store.ErrAppNotFound) {
			t.Errorf("app row %q left behind: err = %v", name, err)
		}
	}
	if len(manager.namespaces) == 0 {
		t.Fatal("the clone copied no secrets, so nothing was proved")
	}
	for ns := range manager.namespaces {
		key := "API_KEY"
		if ns != "web-eu" {
			key = "SHARED_TOKEN"
		}
		if _, err := manager.Resolve(ctx, ns, key); !errors.Is(err, secrets.ErrValueNotFound) {
			t.Errorf("secrets of %q left behind: err = %v", ns, err)
		}
	}
	if value, err := manager.Resolve(ctx, "web", "API_KEY"); err != nil || value != "source-value" {
		t.Errorf("source secret changed: err = %v", err)
	}

	if err := db.DeleteDesiredService(ctx, "holder"); err != nil {
		t.Fatal(err)
	}
	if rec := postClone(t, rt, cookie, "/api/v1/environments/env_src/clone", body); rec.Code != http.StatusCreated {
		t.Fatalf("retry status = %d; body = %s", rec.Code, rec.Body.String())
	}
}
