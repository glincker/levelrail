package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestRotateProjectSharedSecretRestartsConsumersAndHidesValue(t *testing.T) {
	rt, db, mgr, cookie := newRotationRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "api")
	seedApp(t, db, "stray")
	for _, n := range []string{"web", "api"} {
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/DB_PASS", `{"value":"first-value"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/projects/proj_1/env/secrets/DB_PASS/rotate"
	if rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/env/secrets/NOPE/rotate", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing key = %d", rec.Code)
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_missing/env/secrets/DB_PASS/rotate", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing project = %d", rec.Code)
	}
	before := map[string]string{}
	for _, n := range []string{"web", "api", "stray"} {
		svc, _ := db.GetDesiredService(ctx, n)
		before[n] = svc.RestartNonce
	}
	rec := rotationDo(t, rt, cookie, http.MethodPost, path, `{"value":"second-value"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "first-value") || strings.Contains(rec.Body.String(), "second-value") {
		t.Fatal("response leaked a value")
	}
	if v, _ := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_1"), "DB_PASS"); v != "second-value" {
		t.Fatalf("stored value = %q", v)
	}
	for n, want := range map[string]bool{"web": true, "api": true, "stray": false} {
		svc, _ := db.GetDesiredService(ctx, n)
		if (svc.RestartNonce != before[n]) != want {
			t.Fatalf("app %s restarted = %v, want %v", n, !want, want)
		}
	}
}

type flakyRestartStore struct {
	*store.DB
	failApp string
}

func (s *flakyRestartStore) RestartService(ctx context.Context, name string) error {
	if name == s.failApp {
		return errors.New("unhealthy")
	}
	return s.DB.RestartService(ctx, name)
}

func newSharedRotationRig(t *testing.T, failApp string) (*Router, *store.DB, *secrets.Manager, *http.Cookie, *flakyRestartStore) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	mgr := secrets.NewManager(db, mk)
	fs := &flakyRestartStore{DB: db, failApp: failApp}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(mgr))
	rt.apps = fs
	rt.SetSecretRotation(db, 5, 0)
	return rt, db, mgr, loginTestSession(t, rt, db), fs
}

func TestRotateEnvironmentAndOrganizationSharedSecrets(t *testing.T) {
	rt, db, mgr, cookie, _ := newSharedRotationRig(t, "")
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveOrganization(ctx, store.Organization{ID: "org_1", Name: "acme", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectOrganization(ctx, "proj_1", "org_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_1", ProjectID: "proj_1", Name: "staging", CreatedAt: "2026-12-01T00:00:00Z", Kind: store.EnvironmentKindDev, Scope: store.EnvironmentScopeProject}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, db, "envapp")
	seedApp(t, db, "orgapp")
	seedApp(t, db, "loose")
	if err := db.SetServiceEnvironment(ctx, "envapp", "env_1"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "orgapp", "proj_1"); err != nil {
		t.Fatal(err)
	}
	nonce := func(n string) string { s, _ := db.GetDesiredService(ctx, n); return s.RestartNonce }

	cases := []struct {
		base, ns, restarted string
	}{
		{"/api/v1/environments/env_1", store.EnvironmentEnvSecretsKey("env_1"), "envapp"},
		{"/api/v1/organizations/org_1", store.OrganizationEnvSecretsKey("org_1"), "orgapp"},
	}
	for _, c := range cases {
		if rec := rotationDo(t, rt, cookie, http.MethodPut, c.base+"/env/secrets/TOKEN", `{"value":"v1"}`); rec.Code != http.StatusNoContent {
			t.Fatalf("%s set = %d: %s", c.base, rec.Code, rec.Body.String())
		}
		before, looseBefore := nonce(c.restarted), nonce("loose")
		rec := rotationDo(t, rt, cookie, http.MethodPost, c.base+"/env/secrets/TOKEN/rotate", `{"value":"v2"}`)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "v2") {
			t.Fatalf("%s rotate = %d: %s", c.base, rec.Code, rec.Body.String())
		}
		if v, _ := mgr.Resolve(ctx, c.ns, "TOKEN"); v != "v2" {
			t.Fatalf("%s value = %q", c.base, v)
		}
		if nonce(c.restarted) == before || nonce("loose") != looseBefore {
			t.Fatalf("%s restarted wrong apps", c.base)
		}
	}
}

func TestRotateSharedSecretRepeatCallRestartsOnlyUnfinished(t *testing.T) {
	rt, db, mgr, cookie, fs := newSharedRotationRig(t, "bravo")
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"alpha", "bravo", "charlie"} {
		seedApp(t, db, n)
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	nonce := func(n string) string { s, _ := db.GetDesiredService(ctx, n); return s.RestartNonce }
	rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/TOKEN", `{"value":"v1"}`)
	path := "/api/v1/projects/proj_1/env/secrets/TOKEN/rotate"

	rec := rotationDo(t, rt, cookie, http.MethodPost, path, `{"value":"v2"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed restart = %d: %s", rec.Code, rec.Body.String())
	}
	alphaDone, charlieBefore := nonce("alpha"), nonce("charlie")
	if alphaDone == "" || charlieBefore != "" {
		t.Fatalf("first run must restart alpha only: alpha=%q charlie=%q", alphaDone, charlieBefore)
	}

	fs.failApp = ""
	rec = rotationDo(t, rt, cookie, http.MethodPost, path, `{"value":"v3"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "bravo, charlie") || nonce("bravo") != "" {
		t.Fatalf("new value before the retry = %d: %s", rec.Code, rec.Body.String())
	}
	rec = rotationDo(t, rt, cookie, http.MethodPost, path, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"restarts_only":true`) {
		t.Fatalf("repeat = %d: %s", rec.Code, rec.Body.String())
	}
	if nonce("alpha") != alphaDone {
		t.Fatal("repeat call restarted alpha again")
	}
	if nonce("bravo") == "" || nonce("charlie") == "" {
		t.Fatal("repeat call did not restart the unfinished apps")
	}
	if v, _ := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_1"), "TOKEN"); v != "v2" {
		t.Fatalf("repeat call changed the value to %q", v)
	}
}

func TestRotateSharedSecretTwiceWithProtectedApp(t *testing.T) {
	rt, db, mgr, cookie, _ := newSharedRotationRig(t, "")
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"alpha", "bravo"} {
		seedApp(t, db, n)
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	protectForTest(t, db, "alpha")
	nonce := func(n string) string { s, _ := db.GetDesiredService(ctx, n); return s.RestartNonce }
	rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/TOKEN", `{"value":"v1"}`)
	for _, v := range []string{"v2", "v3"} {
		before := nonce("bravo")
		rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/env/secrets/TOKEN/rotate", `{"value":"`+v+`"}`)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, `"held_apps":["alpha"]`) || !strings.Contains(body, "still running on the old value") {
			t.Fatalf("rotate to %s = %d: %s", v, rec.Code, body)
		}
		if got, _ := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_1"), "TOKEN"); got != v {
			t.Fatalf("stored value = %q, want %q", got, v)
		}
		if nonce("bravo") == before || nonce("alpha") != "" {
			t.Fatalf("rotate to %s: bravo %q to %q, alpha %q", v, before, nonce("bravo"), nonce("alpha"))
		}
	}
	if _, err := db.ClearAppProtection(ctx, "alpha"); err != nil {
		t.Fatal(err)
	}
	done := nonce("bravo")
	rt.rotation.Load().engine.Sweep(ctx)
	if nonce("alpha") == "" || nonce("bravo") != done {
		t.Fatalf("after the unprotect: alpha %q, bravo %q, want only alpha restarted", nonce("alpha"), nonce("bravo"))
	}
}

func TestSharedRotationSkipsOnlyTheUnreadableApp(t *testing.T) {
	rt, db, mgr, cookie, _ := newSharedRotationRig(t, "")
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "live", Protected: true, CreatedAt: "2026-12-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"alpha", "bravo", "charlie"} {
		seedApp(t, db, n)
		if err := db.UpdateServiceProject(ctx, n, "proj_1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetServiceEnvironment(ctx, "bravo", "env_prod"); err != nil {
		t.Fatal(err)
	}
	svc, err := db.GetDesiredService(ctx, "bravo")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveReleasedCandidate(ctx, store.AppliedConfig{ServiceName: "bravo", Release: "bravo-1"}, store.ReleasedRecord{
		ServiceName: "bravo", Release: "bravo-1", ReleaseKey: svc.ReleaseKey(), RestartNonce: svc.RestartNonce, Image: svc.Image, Port: svc.Port, Sealed: []byte("broken"),
	}); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.PromoteReleased(ctx, "bravo", "bravo-1", time.Now()); err != nil || !ok {
		t.Fatalf("promote = %v, %v", ok, err)
	}
	nonce := func(n string) string { s, _ := db.GetDesiredService(ctx, n); return s.RestartNonce }
	rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/projects/proj_1/env/secrets/TOKEN", `{"value":"v1"}`)

	rec := rotationDo(t, rt, cookie, http.MethodPost, "/api/v1/projects/proj_1/env/secrets/TOKEN/rotate", `{"value":"v2"}`)
	body := rec.Body.String()
	if rec.Code != http.StatusBadGateway || !strings.Contains(body, "bravo") || strings.Contains(body, "alpha") || strings.Contains(body, "charlie") {
		t.Errorf("rotate = %d: %s, want only bravo named", rec.Code, body)
	}
	if nonce("alpha") == "" || nonce("charlie") == "" || nonce("bravo") != "" {
		t.Errorf("restarts: alpha %q, bravo %q, charlie %q, want all but bravo", nonce("alpha"), nonce("bravo"), nonce("charlie"))
	}
	if v, err := mgr.Resolve(ctx, store.ProjectEnvSecretsKey("proj_1"), "TOKEN"); err != nil || v != "v2" {
		t.Errorf("the new value is not stored: %v", err)
	}
	if err := (rotationBackend{rt: rt}).DeleteValue(ctx, sharedPolicyName("project", "proj_1"), "TOKEN_PREVIOUS"); err != nil {
		t.Errorf("the unreadable copy holds up the expiry of the previous value: %v", err)
	}
}
