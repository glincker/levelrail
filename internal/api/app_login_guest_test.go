package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/accesslog"
)

const guestLinksPath = "/api/v1/apps/web/guest-links"

func (f *authGateFixture) createGuestLink(body string, want int) createGuestLinkResponse {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(f.t, f.cookie, http.MethodPost, guestLinksPath, body))
	if rec.Code != want {
		f.t.Fatalf("create guest link %s = %d %s", body, rec.Code, rec.Body.String())
	}
	var out createGuestLinkResponse
	if rec.Code == http.StatusCreated {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			f.t.Fatal(err)
		}
	}
	return out
}

func guestPath(t *testing.T, raw string) (string, string) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host, u.Path
}

func TestGuestLink_Lifecycle(t *testing.T) {
	f := newLoginGateFixture(t)
	f.createGuestLink(`{"label":"Sam","expires_in":"24h"}`, http.StatusBadRequest)
	f.putLoginGate(`{"enabled":true}`, http.StatusOK)
	for _, body := range []string{`{"label":"Sam"}`, `{"label":"","expires_in":"1h"}`, `{"label":"Sam","expires_in":"3650d"}`} {
		f.createGuestLink(body, http.StatusBadRequest)
	}

	link := f.createGuestLink(`{"label":"Sam","expires_in":"24h"}`, http.StatusCreated)
	host, path := guestPath(t, link.URL)
	if got := accesslog.RedactSecretPath(path); got != "/_guest/redacted" {
		t.Errorf("redacted path = %q", got)
	}

	rec := f.check(host, path, nil)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("exchange = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var sess *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Value != "" {
			sess = c
		}
	}
	if sess == nil || sess.Domain != "" || !sess.HttpOnly || !sess.Secure {
		t.Fatalf("guest cookie = %+v", sess)
	}
	if rec := f.check(host, "/page", nil, sess); rec.Code != http.StatusOK {
		t.Fatalf("guest request = %d", rec.Code)
	}
	if rec := f.check("other.example.com", "/", nil, sess); rec.Code == http.StatusOK {
		t.Error("a guest session worked on another host")
	}
	api := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(api, authedRequest(t, sess, http.MethodGet, "/api/v1/apps", ""))
	if api.Code != http.StatusUnauthorized {
		t.Errorf("guest cookie on the API = %d", api.Code)
	}

	del := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(del, authedRequest(t, f.cookie, http.MethodDelete, guestLinksPath+"/"+link.ID, ""))
	if del.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", del.Code, del.Body.String())
	}
	if rec := f.check(host, "/", nil, sess); rec.Code == http.StatusOK {
		t.Error("a revoked link kept its session")
	}
	if rec := f.check(host, path, nil); rec.Code != http.StatusForbidden {
		t.Errorf("revoked link = %d", rec.Code)
	}
	assertRoutesRequireAuth(t, f.rt, []routeCase{{http.MethodGet, guestLinksPath}, {http.MethodPost, guestLinksPath}, {http.MethodDelete, guestLinksPath + "/x"}})
}

func TestGuestLink_ExpiryRateLimitAndAppDelete(t *testing.T) {
	t.Setenv(envGuestLinkRatePerMinute, "2")
	f := newLoginGateFixture(t)
	ctx := context.Background()
	f.putLoginGate(`{"enabled":true}`, http.StatusOK)
	link := f.createGuestLink(`{"label":"Sam","expires_in":"1h"}`, http.StatusCreated)
	host, path := guestPath(t, link.URL)
	if _, err := f.db.ExecContext(ctx, `UPDATE app_guest_links SET expires_at = ?`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000Z07:00")); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{http.StatusForbidden, http.StatusForbidden, http.StatusTooManyRequests} {
		if rec := f.check(host, path, nil); rec.Code != want {
			t.Errorf("attempt %d = %d, want %d", i, rec.Code, want)
		}
	}
	if err := f.db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	links, err := f.db.ListGuestLinks(ctx, "web")
	if err != nil || len(links) != 0 {
		t.Errorf("links after app delete = %v %v", links, err)
	}
}

func TestGuestLink_SessionCap(t *testing.T) {
	t.Setenv("APP_GUEST_LINK_MAX_SESSIONS_PER_LINK", "2")
	f := newLoginGateFixture(t)
	f.putLoginGate(`{"enabled":true}`, http.StatusOK)
	host, path := guestPath(t, f.createGuestLink(`{"label":"Sam","expires_in":"1h"}`, http.StatusCreated).URL)
	for i, want := range []int{http.StatusFound, http.StatusFound, http.StatusForbidden} {
		if rec := f.check(host, path, nil); rec.Code != want {
			t.Errorf("redemption %d = %d, want %d", i, rec.Code, want)
		}
	}
	if _, err := f.db.ExecContext(context.Background(), `UPDATE app_guest_sessions SET expires_at = ?`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000Z07:00")); err != nil {
		t.Fatal(err)
	}
	if rec := f.check(host, path, nil); rec.Code != http.StatusFound {
		t.Errorf("after sessions expired = %d", rec.Code)
	}
}

func TestGuestLinkToken_CleansPath(t *testing.T) {
	for _, uri := range []string{"/_guest/abc", "//_guest//abc", "/x/../_guest/./abc?q=1"} {
		if got, ok := guestLinkToken(uri); !ok || got != "abc" {
			t.Errorf("guestLinkToken(%q) = %q, %v", uri, got, ok)
		}
	}
}
