package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const projectCloneCanary = "CANARY-clone-5c19"

func TestProjectClone_ConfigOnlyNeverSecretsOrLiveDomains(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_c", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "acme/web:1", Port: 3000, Domains: []string{"shop.example.com"},
		Env:       map[string]string{"MODE": "prod", "API_TOKEN": projectCloneCanary},
		SecretEnv: []store.SecretEnvRef{{Name: "STRIPE_KEY"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_c"); err != nil {
		t.Fatal(err)
	}

	clone := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_c/clone", body))
		return rec
	}

	dry := clone(`{"name":"shop","include":{"env_vars":true,"domains":"placeholder","settings":true},"dry_run":true}`)
	if dry.Code != http.StatusOK {
		t.Fatalf("dry run status = %d: %s", dry.Code, dry.Body.String())
	}
	if strings.Contains(dry.Body.String(), projectCloneCanary) {
		t.Fatal("dry run leaked a secret-looking value")
	}
	if list, _ := db.ListProjects(ctx); len(list) != 1 {
		t.Fatalf("dry run created a project: %d projects", len(list))
	}

	rec := clone(`{"name":"shop","include":{"env_vars":true,"domains":"none","settings":true}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("apply status = %d: %s", rec.Code, rec.Body.String())
	}
	var plan projectClonePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if !plan.Applied || plan.Project.Name != "shop-2" || len(plan.Apps) != 1 || plan.Apps[0].Name != "web-copy" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	got, err := db.GetDesiredService(ctx, "web-copy")
	if err != nil || got == nil {
		t.Fatalf("clone app missing: %v", err)
	}
	if len(got.Domains) != 0 || got.Env["API_TOKEN"] != "" || got.Env["MODE"] != "prod" || !got.Suspended || got.ProjectID != plan.Project.ID {
		t.Fatalf("clone copied the wrong things: %+v", got)
	}
	keys := map[string]bool{}
	for _, k := range plan.SecretKeys {
		keys[k.Key] = true
	}
	if !keys["STRIPE_KEY"] || !keys["API_TOKEN"] {
		t.Fatalf("secret keys not listed: %+v", plan.SecretKeys)
	}
}

func TestProjectClone_ApplyFollowsDenyRulesAndSecretReads(t *testing.T) {
	t.Run("denied new name refuses the whole apply", func(t *testing.T) {
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		ctx := context.Background()
		if err := db.SaveProject(ctx, store.Project{ID: "proj_d", Name: "sec-shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "sec-web", Image: "acme/web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, "sec-web", "proj_d"); err != nil {
			t.Fatal(err)
		}
		denySecApps(t, db)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_d/clone", `{"name":"copy"}`))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("apply = %d %s, want 403", rec.Code, rec.Body.String())
		}
		if list, _ := db.ListProjects(ctx); len(list) != 1 {
			t.Fatalf("refused apply created a project: %d projects", len(list))
		}
		if _, err := db.GetDesiredService(ctx, "sec-web-copy"); !errors.Is(err, store.ErrServiceNotFound) {
			t.Fatalf("app exists after a refused apply: %v", err)
		}
	})
	t.Run("caller without read sensitive gets no registry credential", func(t *testing.T) {
		rt, db := newTestRouter(t)
		ctx := context.Background()
		if err := db.SaveProject(ctx, store.Project{ID: "proj_r", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "acme/web:1", Port: 80, RegistryCredentialID: "cred_1"}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, "web", "proj_r"); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_pc", Name: "tok_pc", TokenHash: hashToken("project-clone-write"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/projects/proj_r/clone", `{"name":"shop-b","include":{"settings":true}}`, "project-clone-write"))
		if rec.Code != http.StatusCreated {
			t.Fatalf("apply = %d %s", rec.Code, rec.Body.String())
		}
		got, err := db.GetDesiredService(ctx, "web-copy")
		if err != nil || got == nil {
			t.Fatalf("clone app missing: %v", err)
		}
		if got.RegistryCredentialID != "" {
			t.Fatal("clone kept the registry credential for a caller without read:sensitive")
		}
	})
}

func TestProjectClone_SettingsDropHostGrantsAndSidecarEnv(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_g", Name: "grants", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "gweb", Image: "acme/web:1", Port: 3000,
		GrantedCaps:      []string{dockerguard.HostNetworkGrantCap, "NET_ADMIN"},
		InternalDNSNames: []string{"alias"},
		Sidecars:         []spec.Sidecar{{Name: "side", Image: "acme/side:1", Env: map[string]string{"SIDE_TOKEN": projectCloneCanary}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "gweb", "proj_g"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_g/clone", `{"name":"grants","include":{"settings":true}}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("apply status = %d: %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "gweb-copy")
	if err != nil || got == nil {
		t.Fatalf("clone app missing: %v", err)
	}
	for _, c := range got.GrantedCaps {
		if dockerguard.IsAnyGrantCap(c) || c == "NET_ADMIN" {
			t.Fatalf("clone kept host grant %q", c)
		}
	}
	if len(got.Sidecars) != 0 || len(got.InitContainers) != 0 || len(got.AdminDevices) != 0 || len(got.InternalDNSNames) != 0 {
		t.Fatalf("clone kept sidecars or devices: %+v", got)
	}
}
