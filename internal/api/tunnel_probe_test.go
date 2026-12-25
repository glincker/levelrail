package api

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/store"
)

func TestObserveTunnelProbe(t *testing.T) {
	seen := &tunnelProbeSeen{host: "example.com"}
	tunnelProbes.Store("n1", seen)
	defer tunnelProbes.Delete("n1")

	h := IngressHopMiddleware(ObserveTunnelProbe(http.NotFoundHandler()))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.9:1000"
	req.Header.Set(tunnelProbeHeader, "n1")
	req.Header.Set("X-Forwarded-Proto", "https")
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !seen.reached.Load() {
		t.Fatal("probe not observed")
	}
	// A forged proto header from an untrusted peer must not count.
	if seen.https.Load() {
		t.Fatal("untrusted X-Forwarded-Proto counted as https")
	}
}

type probeTransport func(*http.Request) *http.Response

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

// arriveAs delivers a probe to this process under host, or under the host it was sent to when empty.
func arriveAs(host string, status int, state *tls.ConnectionState) probeTransport {
	h := IngressHopMiddleware(ObserveTunnelProbe(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	})))
	return func(r *http.Request) *http.Response {
		in := httptest.NewRequest(http.MethodGet, "/", nil)
		in.Header, in.TLS, in.Host = r.Header.Clone(), state, r.URL.Host
		if host != "" {
			in.Host = host
			in.Header.Set("X-Forwarded-Host", r.URL.Host)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, in)
		return rec.Result()
	}
}

func useTunnelTransport(t *testing.T, tr http.RoundTripper) {
	t.Helper()
	prev := tunnelCheckTransport
	tunnelCheckTransport = tr
	t.Cleanup(func() { tunnelCheckTransport = prev })
}

func setDashboardHost(t *testing.T, db *store.DB, host string) {
	t.Helper()
	s, err := db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.PrimaryDomain = host
	if err := db.UpdateIngressSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
}

func checkThisServer(t *testing.T, rt *Router, cookie *http.Cookie, host string) bool {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/settings/cloudflare-tunnel/check", `{"hostname":"`+host+`"}`))
	var got cloudflareTunnelCheck
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v, body = %s", err, rec.Body.String())
	}
	return got.ThisServer
}

// A name counts as ours only when the probe came back to this process over https, under that name.
func TestCheckHostnameThisServer(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	setDashboardHost(t, db, "panel.example.com")

	for name, c := range map[string]struct {
		transport probeTransport
		want      bool
	}{
		"here without cloudflare": {arriveAs("", http.StatusOK, &tls.ConnectionState{}), true},
		"here over http":          {arriveAs("", http.StatusOK, nil), false},
		"here but refused":        {arriveAs("", http.StatusNotFound, &tls.ConnectionState{}), false},
		// The relay forges X-Forwarded-Host, which an untrusted peer may not set.
		"relayed under another name": {arriveAs("other.example.com", http.StatusOK, &tls.ConnectionState{}), false},
		"another server": {func(*http.Request) *http.Response {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			useTunnelTransport(t, c.transport)
			if got := checkThisServer(t, rt, cookie, "panel.example.com"); got != c.want {
				t.Fatalf("this_server = %v, want %v", got, c.want)
			}
		})
	}
}

// An app that relays everything to the dashboard, host included, still is not the dashboard.
func TestCheckHostnameRefusesRelayingApp(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	setDashboardHost(t, db, "panel.example.com")
	if err := db.SaveStaticSite(t.Context(), store.StaticSite{Name: "relay", Domains: []string{"relay.example.com"}}); err != nil {
		t.Fatal(err)
	}
	useTunnelTransport(t, arriveAs("", http.StatusOK, &tls.ConnectionState{}))
	for host, want := range map[string]bool{
		"panel.example.com": true, "relay.example.com": false, "unknown.example.com": false,
	} {
		if got := checkThisServer(t, rt, cookie, host); got != want {
			t.Errorf("%s: this_server = %v, want %v", host, got, want)
		}
	}
}

func TestTunnelServesDashboard(t *testing.T) {
	const dash = "http://host.docker.internal:8080"
	for name, c := range map[string]struct {
		routes []cloudflaretunnel.Route
		want   bool
	}{
		"dashboard":        {[]cloudflaretunnel.Route{{Hostname: "panel.example.com", Service: dash}}, true},
		"wildcard":         {[]cloudflaretunnel.Route{{Hostname: "*.example.com", Service: dash}}, true},
		"app":              {[]cloudflaretunnel.Route{{Hostname: "panel.example.com", Service: "https://host.docker.internal:443"}}, false},
		"path rule first":  {[]cloudflaretunnel.Route{{Hostname: "panel.example.com", Path: "/login", Service: "http://app:80"}, {Hostname: "panel.example.com", Service: dash}}, false},
		"another hostname": {[]cloudflaretunnel.Route{{Hostname: "other.example.com", Service: dash}}, false},
		"none":             {nil, false},
	} {
		if got := tunnelServesDashboard(c.routes, "panel.example.com", dash); got != c.want {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}
