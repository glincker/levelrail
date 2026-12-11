package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const loginGatePath = "/api/v1/apps/web/login-gate"

func newLoginGateFixture(t *testing.T) *authGateFixture {
	t.Helper()
	f := newAuthGateFixture(t, "admin")
	if _, err := f.db.ExecContext(context.Background(), `DELETE FROM domain_auth_gate`); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *authGateFixture) putLoginGate(body string, want int) {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(f.t, f.cookie, http.MethodPut, loginGatePath, body))
	if rec.Code != want {
		f.t.Fatalf("PUT login gate %s = %d %s", body, rec.Code, rec.Body.String())
	}
}

func TestAppLoginGate_ProtectsEveryDomain(t *testing.T) {
	f := newLoginGateFixture(t)
	state, _, _ := newGateSecretToken()
	q := url.Values{"rd": {"https://" + testGateHost + "/"}, "state": {state}}.Encode()

	if rec := f.check(testGateHost, "/", nil); rec.Code == http.StatusOK || rec.Code == http.StatusFound {
		t.Fatalf("ungated check = %d, want a refusal", rec.Code)
	}
	if rec := f.login(q, true); rec.Header().Get("Location") != "" {
		t.Fatalf("login handed a token to an ungated host: %d", rec.Code)
	}

	f.putLoginGate(`{"enabled":true}`, http.StatusOK)
	for _, host := range []string{testGateHost, "other.example.com"} {
		sess := f.signIn(host, "/")
		if rec := f.check(host, "/", nil, sess); rec.Code != http.StatusOK {
			t.Errorf("%s signed in = %d", host, rec.Code)
		}
	}

	sess := f.signIn(testGateHost, "/")
	f.putLoginGate(`{"enabled":false}`, http.StatusOK)
	if rec := f.check(testGateHost, "/", nil, sess); rec.Code == http.StatusOK {
		t.Error("a disabled gate still answers allow")
	}
}

func TestAppLoginGate_Denies(t *testing.T) {
	f := newLoginGateFixture(t)
	ctx := context.Background()
	admin := &store.User{ID: f.adminID, Abilities: []string{AbilityRoot}}
	for name, tc := range map[string]struct {
		allow string
		user  *store.User
	}{
		"unknown preset":      {"everyone", admin},
		"empty preset":        {"", admin},
		"admins without root": {store.LoginGateAllowAdmins, &store.User{ID: f.adminID}},
		"viewer without read": {store.LoginGateAllowAppViewers, &store.User{ID: f.adminID}},
	} {
		ok, _, err := f.rt.authorizeLoginGate(ctx, store.AppLoginGate{App: "web", Enabled: true, Allow: tc.allow}, tc.user)
		if err != nil || ok {
			t.Errorf("%s: allowed=%v err=%v", name, ok, err)
		}
	}

	f.putLoginGate(`{"enabled":true,"allow":"everyone"}`, http.StatusBadRequest)
	f.putLoginGate(`{"enabled":true,"extra":1}`, http.StatusBadRequest)
	if err := f.db.SaveDesiredService(ctx, store.DesiredService{Name: "bare", Image: "img:v1", Port: 8080}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodPut, "/api/v1/apps/bare/login-gate", `{"enabled":true}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("enable without domains = %d", rec.Code)
	}
	assertRoutesRequireAuth(t, f.rt, []routeCase{{http.MethodGet, loginGatePath}, {http.MethodPut, loginGatePath}})
}
