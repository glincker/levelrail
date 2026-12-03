package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// passNudger stands in for the ingress reconciler: each nudge applies a pass.
type passNudger struct {
	rt     *Router
	routes map[string]bool
}

func (n passNudger) Nudge() {
	seq := ingress.BeginPass()
	app := n.rt.runtimeSettings.String(context.Background(), runtimesettings.KeyIngressDefaultApp)
	st := ingress.DefaultAppState{App: app, Routed: n.routes[app], HTTP: true, HTTPS: true, Addresses: []string{"203.0.113.7"}}
	if app != "" && !st.Routed {
		st.Reason = "the app has no running backend yet"
	}
	ingress.SetDefaultAppState(st)
	ingress.EndPass(seq)
}

func TestIngressDefaultApp(t *testing.T) {
	rt, db := newTestRouter(t)
	for _, name := range []string{"web", "down"} {
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: name, Image: name + ":v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	rt.reconcileNudger = passNudger{rt: rt, routes: map[string]bool{"web": true}}
	const path = "/api/v1/settings/ingress/default-app"
	const hosting = "/api/v1/settings/runtime/ingress.ip_hosting"
	admin := loginTestSession(t, rt, db)
	call := func(cookie *http.Cookie, method, p, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, p, body))
		return rec
	}
	want := func(rec *httptest.ResponseRecorder, code int, contains string) {
		t.Helper()
		if rec.Code != code || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("got %d %s, want %d containing %q", rec.Code, rec.Body, code, contains)
		}
	}
	current := func() string { return rt.runtimeSettings.String(t.Context(), runtimesettings.KeyIngressDefaultApp) }

	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodGet, path}, {http.MethodPut, path}, {http.MethodDelete, path}})
	writer := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "writer@levelrail.dev", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityDeploy}).ID)
	want(call(writer, http.MethodPut, path, `{"app":"web","confirm_weakening":true}`), http.StatusForbidden, "")

	want(call(admin, http.MethodPut, path, `{"app":"web"}`), http.StatusBadRequest, errCodeConfirmRequired)
	want(call(admin, http.MethodPut, path, `{"app":"nope","confirm_weakening":true}`), http.StatusBadRequest, "there is no app named nope")
	want(call(admin, http.MethodPut, "/api/v1/settings/runtime/ingress.default_app", `{"value":"web"}`), http.StatusBadRequest, errCodeConfirmRequired)

	rec := call(admin, http.MethodPut, path, `{"app":"web","confirm_weakening":true}`)
	want(rec, http.StatusOK, `"routed":true`)
	var res ingressDefaultAppResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.Verified || len(res.URLs) != 2 {
		t.Fatalf("resource = %+v %v", res, err)
	}

	want(call(admin, http.MethodPut, path, `{"app":"down","confirm_weakening":true}`), http.StatusConflict, "no running backend")
	if current() != "web" {
		t.Fatalf("not reverted, default app = %q", current())
	}

	want(call(admin, http.MethodPut, hosting, `{"value":"public","confirm_weakening":true}`), http.StatusBadRequest, "web is the default app")
	want(call(admin, http.MethodDelete, path, ""), http.StatusOK, `"app":""`)
	want(call(admin, http.MethodPut, hosting, `{"value":"public","confirm_weakening":true}`), http.StatusOK, `"public"`)
	want(call(admin, http.MethodPut, path, `{"app":"web","confirm_weakening":true}`), http.StatusBadRequest, "ip_hosting is public")
	if current() != "" {
		t.Fatalf("default app = %q", current())
	}
}

func TestIngressDefaultAppNeverUndoesLaterWritesOrOutlivesItsApp(t *testing.T) {
	rt, db := newTestRouter(t)
	const key = runtimesettings.KeyIngressDefaultApp
	for _, name := range []string{"web", "next"} {
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: name, Image: name + ":v1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if ingress.IsDashboardCookie(name) {
			t.Fatalf("%s is not a cookie", name)
		}
	}
	for _, name := range []string{sessionCookieName, oauthBindingCookieName, loginCodeCookie, approvalCookie, trustedCookie, samlFlowCookie, gateCookieName(gateCookieSession, true), gateCookieName(gateCookieState, false)} {
		if !ingress.IsDashboardCookie(name) {
			t.Errorf("the ingress does not strip dashboard cookie %s", name)
		}
	}
	current := func() string { return rt.runtimeSettings.String(t.Context(), key) }
	set := func(v string) runtimesettings.Setting {
		s, err := rt.runtimeSettings.Set(t.Context(), key, json.RawMessage(v), "test")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	r := httptest.NewRequest(http.MethodPut, "/", nil)
	before, after := set(`"web"`), set(`"next"`)
	set(`""`)
	if rt.revertDefaultApp(r, before, after) || current() != "" {
		t.Fatalf("revert undid a later off, default app = %q", current())
	}
	before, after = set(`"web"`), set(`"next"`)
	if !rt.revertDefaultApp(r, before, after) || current() != "web" {
		t.Fatalf("revert did not restore, default app = %q", current())
	}

	if err := rt.ForgetDefaultApp(t.Context(), "next", "test", true); err != nil || current() != "web" {
		t.Fatalf("another app cleared the setting: %q %v", current(), err)
	}
	if _, err := rt.deleteApp(t.Context(), "web"); err != nil {
		t.Fatal(err)
	}
	if current() != "" {
		t.Fatalf("default app after delete = %q", current())
	}
	entries, err := db.ListAuditEntries(t.Context(), 10, nil, store.AuditEntryFilter{ActorType: "system", Action: AuditActionSettingsChange})
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Detail, `"old":"web"`) {
		t.Fatalf("audit = %+v %v", entries, err)
	}

	// An environment seed is covered by a saved empty value, but only on delete.
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { return "next", k == "APP_INGRESS_DEFAULT_APP" })
	if err := db.DeleteRuntimeSetting(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	if err := rt.ForgetDefaultApp(t.Context(), "next", "test", false); err != nil || current() != "next" {
		t.Fatalf("a pass cleared an environment seed: %q %v", current(), err)
	}
	if _, err := rt.deleteApp(t.Context(), "next"); err != nil || current() != "" {
		t.Fatalf("seeded default app after delete = %q %v", current(), err)
	}
}
