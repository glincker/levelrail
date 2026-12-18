package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

var templateCanaries = []string{
	"CANARYflagvalue9f3a", "CANARYbearer77aa", "ghp_CANARYusername0123456789",
	"CANARYpa/ss#word", "CANARYquery55", "T0CANARY/B0CANARY/XXCANARY", "CANARYdiscord/tokendisc",
}

func canaryService(name string) store.DesiredService {
	return store.DesiredService{
		Name: name, Image: "acme/web:1", Port: 3000,
		Command: []string{
			"serve", "--api-token=CANARYflagvalue9f3a", "--password", "CANARYflagvalue9f3a",
			"sh", "-c", `curl -H "Authorization: Bearer CANARYbearer77aa" https://ghp_CANARYusername0123456789@github.com/o/r && DB=postgres://u:CANARYpa/ss#word@db/x && curl "https://x.test/y?api_key=CANARYquery55" https://hooks.slack.com/services/T0CANARY/B0CANARY/XXCANARY https://discord.com/api/webhooks/CANARYdiscord/tokendisc`,
		},
		Entrypoint: []string{"run", "--secret=CANARYflagvalue9f3a"},
		Labels:     map[string]string{"traefik.auth": "admin:$apr1$CANARYhash"},
		Env:        map[string]string{"MODE": "prod", "HOOK": "https://hooks.slack.com/services/T0CANARY/B0CANARY/XXCANARY"},
	}
}

func assertNoCanary(t *testing.T, label, blob string) {
	t.Helper()
	for _, c := range append(templateCanaries, "CANARYhash") {
		if strings.Contains(blob, c) {
			t.Errorf("%s contains %q:\n%s", label, c, blob)
		}
	}
}

func TestSaveAsTemplate_CommandsAndURLsStayOut(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_c", Name: "canary", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, canaryService(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_c"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/projects/proj_c/save-as-template", "/api/v1/apps/api/save-as-template"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, `{"name":"Canary"}`))
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s status = %d: %s", path, rec.Code, rec.Body.String())
		}
		assertNoCanary(t, path+" response", rec.Body.String())
	}
	list, err := db.ListCustomTemplates(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("stored = %d, err %v", len(list), err)
	}
	for _, tpl := range list {
		assertNoCanary(t, "stored "+tpl.SourceApp, tpl.Compose)
		if !strings.Contains(tpl.Compose, "_COMMAND_SECRET_1}") || !strings.Contains(tpl.Compose, "MODE") {
			t.Errorf("compose lacks placeholder or plain env:\n%s", tpl.Compose)
		}
	}
}

func TestSaveProjectAsTemplate_DeniedAppRefusesWholeSave(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_d", Name: "deny", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"open-app", "hidden-app"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, name, "proj_d"); err != nil {
			t.Fatal(err)
		}
	}
	u := storeUserWithAbilitiesForTest(t, db, "tpl@deny.test", []string{AbilityRead, AbilityWrite})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_tpl_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:hidden-app"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_tpl_deny", "pol_tpl_deny", store.PrincipalTypeUser, u.ID); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, u.ID), http.MethodPost, "/api/v1/projects/proj_d/save-as-template", `{"name":"x"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if list, _ := db.ListCustomTemplates(ctx); len(list) != 0 {
		t.Fatalf("a template was saved despite the denied app")
	}
}

func TestSaveAsTemplate_InstallFillsCommandSecret(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.composeSecrets = memComposeSecrets{}
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	const value = "CANARYinstall-pass"
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "acme/web:1", Port: 3000,
		Command:    []string{"serve", "--password", value, "sh", "-c", "curl -u x --api-key='" + value + " two'"},
		Entrypoint: []string{"run", "--token=" + value},
	}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/save-as-template", `{"name":"Cmd"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	list, err := db.ListCustomTemplates(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("stored = %d, err %v", len(list), err)
	}
	if strings.Contains(list[0].Compose, "CANARYinstall") || strings.Contains(list[0].Compose, "two'") {
		t.Fatalf("stored template keeps the secret:\n%s", list[0].Compose)
	}
	env := map[string]string{
		"WEB_COMMAND_SECRET_1": value, "WEB_COMMAND_SECRET_2": value + " two", "WEB_ENTRYPOINT_SECRET_1": value,
	}
	rec = httptest.NewRecorder()
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/inst/compose", "")
	if _, ok := rt.deployComposeBody(rec, req, "inst", []byte(list[0].Compose), composeDeployOpts{source: store.ComposeRevisionSourceAPI, interpEnv: env}); !ok {
		t.Fatalf("install failed: %d %s", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(ctx, "inst-web")
	if err != nil {
		svc, err = db.GetDesiredService(ctx, "inst")
	}
	if err != nil {
		t.Fatal(err)
	}
	// Desired state keeps placeholders; the values sit sealed per app.
	if strings.Contains(strings.Join(svc.Command, " ")+strings.Join(svc.Entrypoint, " "), value) {
		t.Fatalf("desired state holds the value: %q %q", svc.Command, svc.Entrypoint)
	}
	if !strings.Contains(svc.Command[2], "SERVICE_SECRET_WEB_COMMAND_SECRET_1") || !strings.Contains(svc.Command[5], "SERVICE_SECRET_WEB_COMMAND_SECRET_2") {
		t.Fatalf("placeholders missing: %q", svc.Command)
	}
	// A redeploy of the stored compose without env resolves from the sealed values.
	rec = httptest.NewRecorder()
	if _, ok := rt.deployComposeBody(rec, req, "inst", []byte(list[0].Compose), composeDeployOpts{source: store.ComposeRevisionSourceRollback}); !ok {
		t.Fatalf("redeploy without env failed: %d %s", rec.Code, rec.Body.String())
	}
	if v, err := rt.composeSecrets.Resolve(ctx, svc.Name, compose.PromptedArgSecretKey("WEB_COMMAND_SECRET_1")); err != nil || v != value {
		t.Fatalf("sealed value = %q, %v", v, err)
	}
}
