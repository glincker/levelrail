package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSaveProjectAsTemplate_NoSecretValues(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	const canary = "CANARY-tpl-9f3a"
	if err := db.SaveProject(ctx, store.Project{ID: "proj_t", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "acme/web:1", Port: 3000, Domains: []string{"shop.example.com"},
		Env:       map[string]string{"MODE": "prod", "DB_PASSWORD": canary, "AUTH_TOKEN": canary},
		SecretEnv: []store.SecretEnvRef{{Name: "STRIPE_KEY"}},
		Labels:    map[string]string{"route": "shop.example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_t"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_t/save-as-template", `{"name":"Shop stack"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	list, err := db.ListCustomTemplates(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("stored templates = %d, err %v", len(list), err)
	}
	for name, blob := range map[string]string{"response": rec.Body.String(), "stored": list[0].Compose} {
		if strings.Contains(blob, canary) || strings.Contains(blob, "shop.example.com") {
			t.Fatalf("%s leaked a secret or domain:\n%s", name, blob)
		}
	}
	for _, want := range []string{"MODE", "${SERVICE_SECRET_DB_PASSWORD}", "${SERVICE_SECRET_STRIPE_KEY}"} {
		if !strings.Contains(list[0].Compose, want) {
			t.Errorf("compose missing %q:\n%s", want, list[0].Compose)
		}
	}
}

func TestSaveProjectAsTemplate_Authz(t *testing.T) {
	rt, _ := newTestRouter(t)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/projects/x/save-as-template", strings.NewReader(`{"name":"a"}`)))
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated status = %d", rec.Code)
	}
}

func TestSaveProjectAsTemplate_NeedsWriteOnEachApp(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_w", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "acme/web:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_w"); err != nil {
		t.Fatal(err)
	}
	post := func(tok string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj_w/save-as-template", strings.NewReader(`{"name":"Shop stack"}`))
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	readTok := seedMatrixToken(t, db, "tpl-read", []string{AbilityRead, AbilityWrite})
	attachTestPolicy(t, db, "deny-write-web", "Deny", AbilityWrite, "app:web", store.PrincipalTypeToken, "tpl-read")
	if code := post(readTok); code == http.StatusCreated {
		t.Fatalf("token without write on the app saved a template (status %d)", code)
	}
	okTok := seedMatrixToken(t, db, "tpl-write", []string{AbilityRead, AbilityWrite})
	if code := post(okTok); code != http.StatusCreated {
		t.Fatalf("token with write status = %d, want 201", code)
	}
}
