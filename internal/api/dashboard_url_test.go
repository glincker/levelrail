package api

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNormalizeDashboardURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "", want: ""},
		{in: "  ", want: ""},
		{in: "https://dash.example.com", want: "https://dash.example.com"},
		{in: "https://dash.example.com/", want: "https://dash.example.com"},
		{in: " http://203.0.113.7:8080 ", want: "http://203.0.113.7:8080"},
		{in: "dash.example.com", wantErr: true},
		{in: "ftp://dash.example.com", wantErr: true},
		{in: "https://", wantErr: true},
		{in: "https://dash.example.com/app", wantErr: true},
		{in: "https://dash.example.com/?x=1", wantErr: true},
		{in: "https://user:pw@dash.example.com", wantErr: true}, //nolint:gosec // not a credential, a rejected-input case
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := normalizeDashboardURL(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDashboardURLHandlers(t *testing.T) {
	rt, db := newTestRouter(t)
	setDashboardHost(t, db, "dash.example.com")
	useTunnelTransport(t, arriveAs("", http.StatusOK, &tls.ConnectionState{}))
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/dashboard-url", `{"dashboard_url":"https://dash.example.com/"}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("PUT https url over plain http: status = %d, want 409 (would lock the operator out)", rec.Code)
	}

	viaCaddy := authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/dashboard-url", `{"dashboard_url":"https://dash.example.com/"}`)
	viaCaddy.RemoteAddr = "127.0.0.1:40000"
	viaCaddy.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, viaCaddy)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/settings/dashboard-url", ""))
	var got dashboardURLResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DashboardURL != "https://dash.example.com" {
		t.Errorf("GET dashboard_url = %q, want normalized https://dash.example.com", got.DashboardURL)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/dashboard-url", `{"dashboard_url":"not a url"}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("invalid PUT status = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/settings/dashboard-url", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated PUT status = %d, want 401", rec.Code)
	}
}

// An https URL is saved only once it is proven, or confirmed where it cannot be checked.
func TestDashboardURLIsVerifiedBeforeSaving(t *testing.T) {
	here := arriveAs("", http.StatusOK, &tls.ConnectionState{})
	elsewhere := probeTransport(func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody}
	})
	for name, c := range map[string]struct {
		url         string
		transport   probeTransport
		confirmable bool
	}{
		"another server":  {"https://panel.example.com", elsewhere, false},
		"relaying app":    {"https://relay.example.com", here, false},
		"unmanaged proxy": {"https://proxy.example.com", here, true},
		"private name":    {"https://nas.local", elsewhere, true},
		"other port":      {"https://panel.example.com:8443", elsewhere, true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			setDashboardHost(t, db, "panel.example.com")
			if err := db.SaveStaticSite(t.Context(), store.StaticSite{Name: "relay", Domains: []string{"relay.example.com"}}); err != nil {
				t.Fatal(err)
			}
			useTunnelTransport(t, c.transport)
			save := func(extra string) (int, string) {
				req := authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/dashboard-url", `{"dashboard_url":"`+c.url+`"`+extra+`}`)
				req.RemoteAddr = "127.0.0.1:40000"
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, req)
				var refused codedError
				_ = json.Unmarshal(rec.Body.Bytes(), &refused)
				return rec.Code, refused.Code
			}
			code, reason := save("")
			if code != http.StatusConflict || (reason == errCodeDashboardURLUnverified) != c.confirmable {
				t.Fatalf("unconfirmed save = %d %q, confirmable %v", code, reason, c.confirmable)
			}
			if u, _ := db.GetDashboardURL(t.Context()); u != "" {
				t.Fatalf("a refused save stored %q", u)
			}
			want := http.StatusConflict
			if c.confirmable {
				want = http.StatusOK
			}
			if code, _ := save(`,"accept_unverified":true`); code != want {
				t.Fatalf("confirmed save = %d, want %d", code, want)
			}
		})
	}
}

func TestInsecureLoginAllowedOnlyFromTheServerItself(t *testing.T) {
	rt, db := newTestRouter(t)
	if err := db.SetDashboardURL(t.Context(), "https://dash.example.com"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		peer, host, header string
		refused            bool
	}{
		"ssh tunnel":               {peer: "127.0.0.1:40000", host: "localhost:8080"},
		"ipv6 loopback":            {peer: "[::1]:40000", host: "[::1]:8080"},
		"remote peer":              {peer: "203.0.113.7:40000", host: "localhost:8080", refused: true},
		"local proxy, public host": {peer: "127.0.0.1:40000", host: "dash.example.com", refused: true},
		"local proxy, forwarded":   {peer: "127.0.0.1:40000", host: "localhost:8080", header: "X-Forwarded-For", refused: true},
		"local proxy, scheme":      {peer: "127.0.0.1:40000", host: "localhost:8080", header: "X-Forwarded-Proto", refused: true},
		"local connector":          {peer: "127.0.0.1:40000", host: "localhost:8080", header: "Cf-Connecting-Ip", refused: true},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
		req.RemoteAddr, req.Host = c.peer, c.host
		if c.header != "" {
			req.Header.Set(c.header, "http")
		}
		if got := rt.refuseInsecureLogin(httptest.NewRecorder(), req); got != c.refused {
			t.Errorf("%s: refused = %v, want %v", name, got, c.refused)
		}
	}
}

func TestDashboardMoveKeepsOldHostUntilAdminArrives(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	cookie := loginTestSession(t, rt, db)
	setDashboardHost(t, db, "old.example.com")
	if err := db.SetDashboardURL(ctx, "https://old.example.com"); err != nil {
		t.Fatal(err)
	}
	setDashboardHost(t, db, "new.example.com")

	visit := func(host string, https bool) {
		t.Helper()
		r := authedRequest(t, cookie, http.MethodGet, "/api/v1/auth/session", "")
		r.Host = host
		if https {
			r.TLS = &tls.ConnectionState{}
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("session at %s = %d", host, rec.Code)
		}
	}
	check := func(wantURL string, wantOld int) {
		t.Helper()
		saved, err := db.GetDashboardURL(ctx)
		if err != nil || saved != wantURL {
			t.Fatalf("dashboard url = %q, %v; want %q", saved, err, wantURL)
		}
		if old, err := db.PreviousDashboardHosts(ctx); err != nil || len(old) != wantOld {
			t.Fatalf("previous hosts = %v, %v; want %d", old, err, wantOld)
		}
	}
	visit("old.example.com", true)
	visit("new.example.com", false)
	rt.settleDashboardMove(&http.Request{Host: "new.example.com", TLS: &tls.ConnectionState{}}, []string{AbilityRead})
	check("https://old.example.com", 1)
	visit("new.example.com", true)
	check("https://new.example.com", 0)
}

// An app on a host the dashboard still answers at would receive the admin session cookie.
func TestDashboardHostsCannotBeClaimedDuringMove(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	setDashboardHost(t, db, "old.example.com")
	setDashboardHost(t, db, "new.example.com")
	if err := db.SetDashboardURL(ctx, "https://panel.example.com:8443"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "nginx:1.27", Port: 80}); err != nil {
		t.Fatal(err)
	}
	const plain = "lr_test_move_writer"
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok", Name: "writer", TokenHash: hashToken(plain), Abilities: []string{AbilityWrite, AbilityDeploy}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	claim := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct{ host, owner string }{
		{"old.example.com", "previous domain"},
		{"panel.example.com", "dashboard URL"},
	} {
		for name, rec := range map[string]*httptest.ResponseRecorder{
			"edit domains": claim(http.MethodPatch, "/api/v1/apps/shop/domains", `{"add":["`+c.host+`"]}`),
			"compose":      claim(http.MethodPost, "/api/v1/apps/stack/compose", composeWithDomain(c.host)),
		} {
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), c.owner) {
				t.Errorf("%s claiming %s = %d %s, want 409 naming the %s", name, c.host, rec.Code, rec.Body.String(), c.owner)
			}
		}
	}

	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/ingress", `{"primary_domain":"old.example.com"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("root moving the primary domain back = %d %s, want 200", rec.Code, rec.Body.String())
	}

	if _, err := db.ExecContext(ctx, `DROP TABLE fixit_settings`); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	if rt.refusePlatformDomains(rec, httptest.NewRequest(http.MethodPatch, "/", nil), []string{"free.example.com"}) || rec.Code != http.StatusInternalServerError {
		t.Errorf("claim with unreadable previous hosts = %d, want it refused with 500", rec.Code)
	}
}
