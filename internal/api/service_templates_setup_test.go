package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// newSetupFixture is a router with secrets and one unauthenticated relay.
func newSetupFixture(t *testing.T, primaryDomain bool) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	m := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithComposeSecrets(m), WithSecretSetter(m))
	rt.emailSecrets = unusedSecrets{}
	ctx := context.Background()
	if err := db.UpsertEmailProvider(ctx, store.EmailProvider{ID: "prov_1", Role: store.EmailRolePrimary, Enabled: true, Name: "relay", Backend: store.EmailBackendSMTP, SMTPHost: "mx.test", SMTPPort: 587, SMTPFrom: "no@example.com"}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	if primaryDomain {
		s, err := db.GetIngressSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		s.PrimaryDomain = testGateCP
		if err := db.UpdateIngressSettings(ctx, s); err != nil {
			t.Fatal(err)
		}
		rt.SetGate(testGateSecret, DefaultGateSettings())
	}
	return rt, db, cookie
}

func TestInstallTemplate_HoldsFirstVisitorAdmin(t *testing.T) {
	const install = "/api/v1/service-templates/wikijs/install"
	rt, db, cookie := newSetupFixture(t, true)
	ctx := context.Background()

	var resp templateInstallResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, install, `{"name":"wiki","domains":{"wiki":"wiki.example.com"}}`, http.StatusOK), &resp)
	if resp.Setup == nil || !resp.Setup.Held || resp.Setup.Service != "wiki-wiki" {
		t.Fatalf("setup = %+v", resp.Setup)
	}
	if g, ok, err := db.LoginGateForDomain(ctx, "wiki.example.com"); err != nil || !ok || !g.Enabled {
		t.Fatalf("the public route is not held: %+v %v %v", g, ok, err)
	}
	composeDo(t, rt, cookie, http.MethodPost, install, `{"name":"open","hold_setup":false}`, http.StatusOK)
	if _, ok, _ := db.GetAppLoginGate(ctx, "open-wiki"); ok {
		t.Error("an opted out install was held")
	}

	release := "/api/v1/apps/wiki-wiki/setup-hold/release"
	req := httptest.NewRequest(http.MethodPost, release, nil)
	req.Header.Set("Authorization", "Bearer "+seedMatrixToken(t, db, "reader", []string{AbilityRead}))
	if got := servePolicy(rt, req).Code; got != http.StatusForbidden {
		t.Errorf("release with read only = %d, want 403", got)
	}
	composeDo(t, rt, cookie, http.MethodPost, release, "", http.StatusOK)
	if _, ok, _ := db.LoginGateForDomain(ctx, "wiki.example.com"); ok {
		t.Error("the app is still held after the release")
	}

	// A gate an administrator set is not a setup hold.
	if err := db.SetAppLoginGate(ctx, store.AppLoginGate{App: "wiki-wiki", Enabled: true, Allow: store.LoginGateAllowAdmins}); err != nil {
		t.Fatal(err)
	}
	composeDo(t, rt, cookie, http.MethodPost, release, "", http.StatusConflict)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodPost, release}})
}

func TestReleaseSetupHold_RefusesAgents(t *testing.T) {
	rt, db, _ := newSetupFixture(t, true)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HoldAppForSetup(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	const token = "agent-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bot", Name: "bot", AgentName: "bot", TokenHash: hashToken(token), Abilities: []string{AbilityDeploy, AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/setup-hold/release", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if got := servePolicy(rt, req).Code; got != http.StatusForbidden {
		t.Fatalf("agent release = %d, want 403", got)
	}
	if g, _, _ := db.GetAppLoginGate(ctx, "web"); !g.Enabled {
		t.Fatal("an agent opened the app")
	}
}

func TestInstallTemplate_SaysWhenItCannotHold(t *testing.T) {
	rt, _, cookie := newSetupFixture(t, false)
	var resp templateInstallResponse
	_ = json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/wikijs/install", `{"name":"wiki"}`, http.StatusOK), &resp)
	if resp.Setup == nil || resp.Setup.Held || resp.Setup.HoldReason != holdReasonNoPrimaryDomain {
		t.Fatalf("setup = %+v", resp.Setup)
	}
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/wikijs/install", `{"name":"two","hold_setup":true}`, http.StatusBadRequest)
}

func TestPlanTemplateMail_Refusals(t *testing.T) {
	rt, db, cookie := newSetupFixture(t, false)
	const wiki = "/api/v1/service-templates/wikijs/install"
	composeDo(t, rt, cookie, http.MethodPost, wiki, `{"name":"a","mail":{"provider_id":"prov_1"}}`, http.StatusBadRequest)
	req := httptest.NewRequest(http.MethodPost, wiki, strings.NewReader(`{"name":"a","mail":{"provider_id":"prov_1"}}`))
	req.Header.Set("Authorization", "Bearer "+seedMatrixToken(t, db, "deployer", []string{AbilityDeploy}))
	if got := servePolicy(rt, req).Code; got != http.StatusForbidden {
		t.Errorf("mail without root = %d, want 403", got)
	}
	if _, err := db.GetDesiredService(t.Context(), "a-wiki"); err == nil {
		t.Error("a refused mail request still installed the app")
	}
}

func TestTemplateServiceSaved_ConnectsMappedMail(t *testing.T) {
	rt, db, _ := newSetupFixture(t, false)
	ctx := context.Background()
	svc := store.DesiredService{Name: "blog-ghost", AppID: "blog", Image: "ghost:5", Port: 2368, TemplateID: "ghost"}
	if err := db.SaveApp(ctx, store.App{ID: "blog", Name: "blog", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	mail := templateMailEnv(&svc)
	if mail["mail__options__host"] != "{host}" {
		t.Fatalf("mail map = %v", mail)
	}
	if other := (store.DesiredService{Name: "blog-db", AppID: "blog", TemplateID: "ghost"}); templateMailEnv(&other) != nil {
		t.Error("the database got a mail map")
	}
	if _, err := rt.attachEmail(ctx, db, &svc, attachAppEmailRequest{ProviderID: "prov_1"}, mail); err != nil {
		t.Fatal(err)
	}
	env, err := AppEmailEnv(db, unusedAppSecrets{})(ctx, svc.Name)
	if err != nil || env["mail__options__host"] != "mx.test" || env["mail__from"] != "no@example.com" || env["SMTP_HOST"] != "" {
		t.Fatalf("env = %v, %v", env, err)
	}
	if _, err := rt.attachEmail(ctx, db, &svc, attachAppEmailRequest{ProviderID: "prov_1"}, mail); err == nil {
		t.Error("a second provider was attached")
	}
	a, _ := db.GetAppEmailAttachment(ctx, svc.Name)
	if names := attachedEnvNames(a.EnvMap); !slices.IsSorted(names) || slices.Contains(names, envSMTPHost) {
		t.Errorf("env names = %v", names)
	}
}

type unusedAppSecrets struct{ appSMTPSecrets }

func TestMappedAppEmailEnv_MasksEveryPasswordValue(t *testing.T) {
	a := store.AppEmailAttachment{AppName: "web", CreatedAt: time.Now(), EnvMap: map[string]string{
		"MAIL_URL": "{scheme}://{auth}{host}:{port}", "MAIL_PASS": "{password}", "MAIL_HOST": "{host}",
	}}
	env := mappedAppEmailEnv(a, appSMTP{Host: "mx.test", Port: 465, Username: "u", Password: "s3cret/longvalue", From: "a@b.co"}, "")
	for _, name := range []string{"MAIL_URL", "MAIL_PASS"} {
		if got := secretmask.Default().Mask("value " + env[name]); strings.Contains(got, env[name]) {
			t.Errorf("%s is readable in output: %s", name, got)
		}
	}
	if got := secretmask.Default().Mask(env["MAIL_HOST"]); got != "mx.test" {
		t.Errorf("the host was masked: %s", got)
	}
}

func composeOf(service string) string {
	return "services:\n  " + service + ":\n    image: example/app:1\n    ports: [\"3000\"]\n"
}

func deployFromTemplate(t *testing.T, rt *Router, cookie *http.Cookie, template, service string) composeDeployResponse {
	t.Helper()
	var resp composeDeployResponse
	body := composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/app/compose?template="+template, composeOf(service), http.StatusOK)
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Setup == nil {
		t.Fatalf("%s: no setup in the response: %s", template, body)
	}
	return resp
}

func hasNotice(notices []composeNoticeResult, text string) bool {
	return slices.ContainsFunc(notices, func(n composeNoticeResult) bool {
		return n.Level == "warning" && strings.Contains(n.Message, text)
	})
}

func TestDeployCompose_TemplatePlansTheSetupHold(t *testing.T) {
	for name, tc := range map[string]struct {
		primaryDomain             bool
		template, service, reason string
		held                      bool
		warning                   string
	}{
		"first visitor":             {true, "wikijs", "wiki", "", true, ""},
		"published default login":   {true, "umami", "umami", "", true, ""},
		"first visitor, no domain":  {false, "wikijs", "wiki", holdReasonNoPrimaryDomain, false, "first becomes its administrator"},
		"default login, no domain":  {false, "umami", "umami", holdReasonNoPrimaryDomain, false, "Change that login now"},
		"no login of its own":       {true, "dozzle", "dozzle", "", false, "no login of its own"},
		"login not recorded":        {true, "outline", "outline", holdReasonUnknownLogin, false, "not recorded"},
		"login service was renamed": {true, "wikijs", "docs", holdReasonUnknownLogin, false, "not recorded"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newSetupFixture(t, tc.primaryDomain)
			resp := deployFromTemplate(t, rt, cookie, tc.template, tc.service)
			if resp.Setup.Held != tc.held || resp.Setup.HoldReason != tc.reason {
				t.Errorf("setup = %+v", resp.Setup)
			}
			if g, _, err := db.GetAppLoginGate(t.Context(), "app-"+tc.service); err != nil || g.SetupHold != tc.held {
				t.Errorf("stored gate = %+v, %v", g, err)
			}
			if tc.warning != "" && !hasNotice(resp.Notices, tc.warning) {
				t.Errorf("notices = %+v, want %q", resp.Notices, tc.warning)
			}
		})
	}
}

func TestDeployCompose_TemplateRedeployKeepsTheReleasedApp(t *testing.T) {
	rt, db, cookie := newSetupFixture(t, true)
	deployFromTemplate(t, rt, cookie, "wikijs", "wiki")
	if resp := deployFromTemplate(t, rt, cookie, "wikijs", "wiki"); !resp.Setup.Held {
		t.Errorf("a redeploy hides the hold: %+v", resp.Setup)
	}
	if _, err := db.ReleaseSetupHold(t.Context(), "app-wiki"); err != nil {
		t.Fatal(err)
	}
	if resp := deployFromTemplate(t, rt, cookie, "wikijs", "wiki"); resp.Setup.Held || resp.Setup.HoldReason != "" {
		t.Errorf("setup after the release = %+v", resp.Setup)
	}
	if _, ok, _ := db.GetAppLoginGate(t.Context(), "app-wiki"); ok {
		t.Error("a redeploy closed an app that was already opened")
	}
}

type failingProjectMove struct{ *store.DB }

func (failingProjectMove) UpdateServiceProject(context.Context, string, string) error {
	return errors.New("project column unavailable")
}

// DeleteDesiredService fails too, so the rollback of the failed deploy has to leave the service in place.
func (failingProjectMove) DeleteDesiredService(context.Context, string) error {
	return errors.New("database is locked")
}

func TestDeployCompose_KeepsTheHoldOfASavedService(t *testing.T) {
	rt, db, cookie := newSetupFixture(t, true)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_a", Name: "a", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	rt.apps = failingProjectMove{db}
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/app/compose?template=wikijs&project_id=proj_a", composeOf("wiki"), http.StatusInternalServerError)
	if _, err := db.GetDesiredService(ctx, "app-wiki"); err != nil {
		t.Fatalf("the scenario needs a saved service: %v", err)
	}
	if g, _, _ := db.GetAppLoginGate(ctx, "app-wiki"); !g.SetupHold {
		t.Error("a deploy that failed after the save opened the app")
	}
}

type unreadableService struct{ *store.DB }

func (unreadableService) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("database is locked")
}

func TestDropUnusedHold_OnlyWhenTheServiceIsMissing(t *testing.T) {
	rt, db, _ := newSetupFixture(t, true)
	ctx := context.Background()
	if _, err := db.HoldAppForSetup(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	s := &templateSetup{wroteHold: true, result: templateSetupResult{Service: "web"}}
	rt.apps = unreadableService{db}
	rt.dropUnusedHold(ctx, s)
	if g, _, _ := db.GetAppLoginGate(ctx, "web"); !g.SetupHold {
		t.Fatal("the hold was dropped while the service state was unknown")
	}
	rt.apps = db
	rt.dropUnusedHold(ctx, s)
	if _, ok, _ := db.GetAppLoginGate(ctx, "web"); ok {
		t.Error("the hold of a service that was never saved is still there")
	}
}

func TestSetupHold_OnlyAPersonOpensIt(t *testing.T) {
	rt, db, _ := newSetupFixture(t, true)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HoldAppForSetup(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	regular, err := rt.lookupBearerToken(ctx, seedMatrixToken(t, db, "ci", []string{AbilityRoot}))
	if err != nil {
		t.Fatal(err)
	}
	link, err := rt.sessions.createPinned(regular.ID, regular.Abilities, "link")
	if err != nil {
		t.Fatal(err)
	}
	const agent = "agent-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bot", Name: "bot", AgentName: "bot", TokenHash: hashToken(agent), Abilities: []string{AbilityRoot}}); err != nil {
		t.Fatal(err)
	}
	pinned := &http.Cookie{Name: sessionCookieName, Value: link, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	for caller, send := range map[string]func(method, path, body string) *httptest.ResponseRecorder{
		"agent": func(method, path, body string) *httptest.ResponseRecorder {
			return gateDo(rt, method, path, agent, body)
		},
		"token link": func(method, path, body string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, pinned, method, path, body))
			return rec
		},
	} {
		for _, c := range [][3]string{
			{http.MethodPost, "/api/v1/apps/web/setup-hold/release", ""},
			{http.MethodPut, "/api/v1/apps/web/login-gate", `{"enabled":false}`},
			{http.MethodPost, "/api/v1/service-templates/wikijs/install", `{"name":"wiki","hold_setup":false}`},
		} {
			if rec := send(c[0], c[1], c[2]); rec.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s = %d, want 403: %s", caller, c[0], c[1], rec.Code, rec.Body.String())
			}
		}
	}
	if g, _, _ := db.GetAppLoginGate(ctx, "web"); !g.SetupHold {
		t.Error("the app was opened without a person")
	}
	if _, err := db.GetDesiredService(ctx, "wiki-wiki"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Errorf("a refused install saved the app: %v", err)
	}
}

type unreadableDomains struct{ GateStore }

func (unreadableDomains) AppRoutedDomains(context.Context, string) ([]string, error) {
	return nil, errors.New("database is locked")
}

func TestReleaseSetupHold_ReadsTheStateBeforeItOpensTheApp(t *testing.T) {
	const release = "/api/v1/apps/web/setup-hold/release"
	rt, db, cookie := newSetupFixture(t, true)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "i:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.HoldAppForSetup(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	gate := rt.gate
	rt.gate = unreadableDomains{gate}
	composeDo(t, rt, cookie, http.MethodPost, release, "", http.StatusServiceUnavailable)
	if g, _, _ := db.GetAppLoginGate(ctx, "web"); !g.SetupHold {
		t.Fatal("a failed request opened the app")
	}
	rt.gate = gate
	var res appLoginGateResource
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, release, "", http.StatusOK), &res); err != nil || res.Enabled || res.SetupHold {
		t.Errorf("state after the release = %+v, %v", res, err)
	}
	events, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventConfigChange}, 10)
	if err != nil || len(events) != 1 {
		t.Errorf("events = %+v, %v", events, err)
	}
}
