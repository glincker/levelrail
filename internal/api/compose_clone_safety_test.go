package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// cloneLockProbe records reads of the "copy" name that ran without its lock until the first member is
// inserted, and can refuse the insert of one member.
type cloneLockProbe struct {
	*store.DB
	failInsert string
	inserted   bool
	unlocked   int
}

func (p *cloneLockProbe) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	if name == "copy" && !p.inserted {
		p.check()
	}
	return p.DB.GetDesiredService(ctx, name)
}

func (p *cloneLockProbe) InsertDesiredService(ctx context.Context, svc store.DesiredService) error {
	p.inserted = true
	p.check()
	if svc.Name == p.failInsert {
		return errors.New("store down")
	}
	return p.DB.InsertDesiredService(ctx, svc)
}

func (p *cloneLockProbe) check() {
	if release, ok := tryLockAppName("copy"); ok {
		release()
		p.unlocked++
	}
}

// composeSafetyRouter serves a two member stack "shop" whose web service has a protected variable.
func composeSafetyRouter(t *testing.T) (*Router, *store.DB, *secrets.Manager, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	manager := secrets.NewManager(db, mk)
	rt := NewRouter(discardLogger(), testBrand(), db, WithDeploySafety(db, stubResolver{digest: newDigest}), WithSecretSetter(manager))
	cookie := loginTestSession(t, rt, db)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, method, path, body))
	}
	const file = "services:\n  api:\n    image: nginx:1\n  web:\n    image: nginx:1\n    environment:\n      MODE: guarded-value\n"
	if rec := call(http.MethodPost, "/api/v1/apps/shop/compose", file); rec.Code != http.StatusOK {
		t.Fatalf("seed stack = %d %s", rec.Code, rec.Body)
	}
	if err := db.SaveAppEnvSettings(t.Context(), store.AppEnvSettings{AppName: "shop-web", SensitiveOverrides: map[string]bool{"MODE": true}, SecretsWriteOnly: true}); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetValue(t.Context(), "shop", "compose_password_db", "example"); err != nil {
		t.Fatal(err)
	}
	return rt, db, manager, call
}

func wantNoService(t *testing.T, db *store.DB, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := db.GetDesiredService(t.Context(), n); !errors.Is(err, store.ErrServiceNotFound) {
			t.Errorf("%s still exists: err = %v", n, err)
		}
	}
}

// App create stores secrets before its row, so a read-only preview of that name must leave them alone.
func TestComposeClonePreview_KeepsSecretsOfNewName(t *testing.T) {
	_, _, manager, call := composeSafetyRouter(t)
	if err := manager.SetValue(t.Context(), "copy", "API_KEY", "example"); err != nil {
		t.Fatal(err)
	}
	if rec := call(http.MethodGet, "/api/v1/apps/shop/compose/clone/preview?new_name=copy", ""); rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	if keys, err := manager.ListKeys(t.Context(), "copy"); err != nil || len(keys) != 1 {
		t.Fatalf("keys = %v err = %v, want API_KEY kept", keys, err)
	}
}

func TestComposeClone_HoldsNameAndCarriesProtection(t *testing.T) {
	rt, db, _, call := composeSafetyRouter(t)
	probe := &cloneLockProbe{DB: db}
	rt.apps, rt.appCompose = probe, probe
	rec := call(http.MethodPost, "/api/v1/apps/shop/compose/clone", `{"new_name":"copy","copy_secrets":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("clone = %d %s", rec.Code, rec.Body)
	}
	if !probe.inserted || probe.unlocked != 0 {
		t.Fatalf("inserted = %v, steps without the name lock = %d", probe.inserted, probe.unlocked)
	}
	if strings.Contains(rec.Body.String(), "guarded-value") {
		t.Fatal("clone response shows a protected value")
	}
	got, err := db.GetAppEnvSettings(t.Context(), "copy-web")
	if err != nil || !got.SecretsWriteOnly || !got.SensitiveOverrides["MODE"] {
		t.Fatalf("copy settings = %+v err = %v", got, err)
	}
}

// The source holds its subnet, so the copy and every later deploy of its saved file must not ask for it.
func TestComposeClone_DropsFixedNetworks(t *testing.T) {
	_, db, _, call := composeSafetyRouter(t)
	const file = "services:\n  web:\n    image: nginx:1\n    networks:\n      lan:\n        ipv4_address: 172.28.5.10\n        aliases: [front]\nnetworks:\n  lan:\n    ipam:\n      config:\n        - subnet: 172.28.5.0/24\n"
	if rec := call(http.MethodPost, "/api/v1/apps/lanapp/compose", file); rec.Code != http.StatusOK {
		t.Fatalf("seed = %d %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/v1/apps/lanapp/compose/clone", `{"new_name":"copy"}`); rec.Code != http.StatusCreated {
		t.Fatalf("clone = %d %s", rec.Code, rec.Body)
	}
	for name, want := range map[string]spec.ServiceNetwork{
		"lanapp-web": {Name: "lan", Subnet: "172.28.5.0/24", IPv4Address: "172.28.5.10", Aliases: []string{"front"}},
		"copy-web":   {Name: "lan", Aliases: []string{"front"}},
	} {
		svc, err := db.GetDesiredService(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if svc.Runtime == nil || !reflect.DeepEqual(svc.Runtime.Networks, []spec.ServiceNetwork{want}) {
			t.Errorf("%s runtime = %+v, want networks %+v", name, svc.Runtime, want)
		}
	}
	rev, err := db.GetComposeRevision(t.Context(), "copy", 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rev.Compose, "172.28.5.") {
		t.Errorf("saved file still has the fixed network:\n%s", rev.Compose)
	}
}

func TestComposeClone_FailedDeployLeavesNothing(t *testing.T) {
	for _, tt := range []struct {
		name string
		prep func(*Router, *cloneLockProbe)
	}{
		{"second member not saved", func(_ *Router, p *cloneLockProbe) { p.failInsert = "copy-web" }},
		{"protection not saved", func(rt *Router, _ *cloneLockProbe) {
			rt.envProtect.settings = unsavableEnvSettings{rt.envProtect.settings}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, manager, call := composeSafetyRouter(t)
			probe := &cloneLockProbe{DB: db}
			rt.apps, rt.appCompose = probe, probe
			tt.prep(rt, probe)
			rec := call(http.MethodPost, "/api/v1/apps/shop/compose/clone", `{"new_name":"copy","copy_secrets":true}`)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("clone = %d %s, want 500", rec.Code, rec.Body)
			}
			if probe.unlocked != 0 {
				t.Errorf("steps without the name lock = %d", probe.unlocked)
			}
			wantNoService(t, db, "copy-api", "copy-web")
			if keys, err := manager.ListKeys(t.Context(), "copy"); err != nil || len(keys) != 0 {
				t.Errorf("copied secrets = %v err = %v, want none", keys, err)
			}
			if _, err := db.GetDesiredService(t.Context(), "shop-web"); err != nil {
				t.Errorf("source member: %v", err)
			}
		})
	}
}

// Secrets of an app that took the name are not the clone's to remove.
func TestDropComposeCloneSecrets_KeepsPlainApp(t *testing.T) {
	rt, db, manager, _ := composeSafetyRouter(t)
	seedApp(t, db, "copy")
	if err := manager.SetValue(t.Context(), "copy", "API_KEY", "example"); err != nil {
		t.Fatal(err)
	}
	rt.dropComposeCloneSecrets(t.Context(), "copy")
	if keys, err := manager.ListKeys(t.Context(), "copy"); err != nil || len(keys) != 1 {
		t.Fatalf("keys = %v err = %v, want API_KEY kept", keys, err)
	}
}

// A redeploy that fails partway removes only the member it added.
func TestComposeDeploy_FailureKeepsExistingMembers(t *testing.T) {
	rt, db, _, call := composeSafetyRouter(t)
	probe := &cloneLockProbe{DB: db, failInsert: "shop-zed"}
	rt.apps, rt.appCompose = probe, probe
	rec := call(http.MethodPost, "/api/v1/apps/shop/compose", "services:\n  api:\n    image: nginx:1\n  mid:\n    image: nginx:1\n  web:\n    image: nginx:1\n  zed:\n    image: nginx:1\n")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("deploy = %d %s, want 500", rec.Code, rec.Body)
	}
	wantNoService(t, db, "shop-mid", "shop-zed")
	for _, n := range []string{"shop-api", "shop-web"} {
		if _, err := db.GetDesiredService(t.Context(), n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestComposeDeploy_RefusesNamesInUse(t *testing.T) {
	_, db, _, call := composeSafetyRouter(t)
	ctx := t.Context()
	for _, n := range []string{"solo", "pair-web", "own"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: n, Image: "redis:7", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	// A plain app linked to its own app group is still a plain app.
	if err := db.SaveApp(ctx, store.App{ID: "own", Name: "own", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "own", AppID: "own", Image: "redis:7", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", RootDir: "/srv/docs"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBranchDeploy(ctx, store.BranchDeploy{ID: "bd_1", AppName: "solo", Branch: "dev", Slug: "dev", DeployAppID: "solo-br-dev", Status: store.BranchDeployFailed, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	const file = "services:\n  web:\n    image: nginx:1\n"
	for _, tt := range []struct{ app, query string }{
		{"docs", "?create_only=true"},
		{"solo-br-dev", "?create_only=true"},
		{"solo", ""},
		{"own", ""},
		{"pair", ""},
	} {
		if rec := call(http.MethodPost, "/api/v1/apps/"+tt.app+"/compose"+tt.query, file); rec.Code != http.StatusConflict {
			t.Errorf("%s%s = %d %s, want 409", tt.app, tt.query, rec.Code, rec.Body)
		}
	}
	for _, n := range []string{"solo", "pair-web", "own"} {
		if svc, err := db.GetDesiredService(ctx, n); err != nil || svc.Image != "redis:7" {
			t.Errorf("%s = %v, %v, want it unchanged", n, svc, err)
		}
	}
	wantNoService(t, db, "docs-web", "solo-br-dev-web", "solo-web", "own-web")
}

// The bundle import asks for replace plus the typed name, so it may still take over a plain app.
func TestImportAppBundle_ConfirmedReplaceOfPlainApp(t *testing.T) {
	_, db, _, call := composeSafetyRouter(t)
	seedApp(t, db, "solo")
	exported := call(http.MethodGet, "/api/v1/apps/solo/export?format=compose", "")
	if exported.Code != http.StatusOK {
		t.Fatalf("export = %d %s", exported.Code, exported.Body)
	}
	rec := call(http.MethodPost, "/api/v1/apps/import-bundle?name=solo&replace=true&confirm=solo", exported.Body.String())
	if rec.Code != http.StatusCreated {
		t.Fatalf("replace = %d %s, want 201", rec.Code, rec.Body)
	}
	var out appBundleImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !out.Replaces {
		t.Fatalf("response = %+v err = %v", out, err)
	}
}

func TestCanary_EnvProtection(t *testing.T) {
	setup := func(t *testing.T) (*Router, *store.DB) {
		t.Helper()
		rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
		if err := db.SaveAppEnvSettings(t.Context(), store.AppEnvSettings{AppName: "web", SecretsWriteOnly: true}); err != nil {
			t.Fatal(err)
		}
		return rt, db
	}
	start := func(t *testing.T, rt *Router) int {
		t.Helper()
		return canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":10}`).Code
	}
	t.Run("carried", func(t *testing.T) {
		rt, db := setup(t)
		if code := start(t, rt); code >= http.StatusBadRequest {
			t.Fatalf("start = %d", code)
		}
		if got, err := db.GetAppEnvSettings(t.Context(), "web--canary"); err != nil || !got.SecretsWriteOnly {
			t.Fatalf("canary settings = %+v err = %v", got, err)
		}
	})
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := setup(t)
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)
			if code := start(t, rt); code != http.StatusInternalServerError {
				t.Fatalf("start = %d, want 500", code)
			}
			wantNoService(t, db, "web--canary")
		})
	}
}

func TestEnvironmentClone_EnvProtection(t *testing.T) {
	const body = `{"new_environment_name":"qa","copy_secret_values":true}`
	setup := func(t *testing.T) (*Router, *secrets.Manager, string) {
		t.Helper()
		rt, manager, _, token := cloneConsentRouter(t)
		if err := rt.envProtect.settings.SaveAppEnvSettings(t.Context(), store.AppEnvSettings{AppName: "web", SecretsWriteOnly: true}); err != nil {
			t.Fatal(err)
		}
		return rt, manager, token
	}
	t.Run("carried", func(t *testing.T) {
		rt, _, token := setup(t)
		if rec := postCloneBearer(rt, token, body); rec.Code != http.StatusCreated {
			t.Fatalf("clone = %d %s", rec.Code, rec.Body)
		}
		if got, err := rt.envProtect.settings.GetAppEnvSettings(t.Context(), "web-qa"); err != nil || !got.SecretsWriteOnly {
			t.Fatalf("clone settings = %+v err = %v", got, err)
		}
	})
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, manager, token := setup(t)
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)
			if rec := postCloneBearer(rt, token, body); rec.Code != http.StatusInternalServerError {
				t.Fatalf("clone = %d %s, want 500", rec.Code, rec.Body)
			}
			svcs, err := rt.apps.ListDesiredServices(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range svcs {
				if strings.HasSuffix(s.Name, "-qa") {
					t.Errorf("clone %s survived", s.Name)
				}
			}
			if keys, err := manager.ListKeys(t.Context(), "web-qa"); err != nil || len(keys) != 0 {
				t.Errorf("clone secrets = %v err = %v, want none", keys, err)
			}
		})
	}
}
