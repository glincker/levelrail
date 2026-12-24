package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// serveProbe points every probe at a TLS test server, whatever the host name.
func serveProbe(t *testing.T, h http.HandlerFunc) http.RoundTripper {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	tr, ok := srv.Client().Transport.(*http.Transport)
	if !ok {
		t.Fatal("unexpected transport")
	}
	tr = tr.Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	return tr
}

func useProbeTransport(t *testing.T, tr http.RoundTripper) {
	t.Helper()
	old := dashboardProbeTransport
	dashboardProbeTransport = tr
	t.Cleanup(func() { dashboardProbeTransport = old })
}

func setProbeDomain(t *testing.T, db *store.DB, domain string) {
	t.Helper()
	if err := db.UpdateIngressSettings(context.Background(), store.IngressSettings{ACMEEnabled: true, ACMEEmail: "ops@example.com", PrimaryDomain: domain}); err != nil {
		t.Fatalf("ingress settings: %v", err)
	}
}

// newProbeRouter adds the fix engine's attempt store, which newTestRouter leaves out.
func newProbeRouter(t *testing.T) (*Router, *store.DB) {
	t.Helper()
	_, db := newTestRouter(t)
	return NewRouter(discardLogger(), testBrand(), db, WithFixit(db)), db
}

func TestDashboardHTTPSFixSurvivesNotReadyProbe(t *testing.T) {
	rt, db := newProbeRouter(t)
	ctx := context.Background()
	setProbeDomain(t, db, "example.com")
	const id = "settings.dashboard_url.https"

	useProbeTransport(t, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("no such host") }))
	res, err := rt.fixitEngine().Apply(ctx, id, "tester", nil)
	if err != nil || res.Outcome != fixit.OutcomeStillFailing {
		t.Fatalf("apply before DNS = %q, %v", res.Outcome, err)
	}
	v, err := rt.fixitEngine().Preview(ctx, id)
	if err != nil || v.State != fixit.StateOffer || v.Kind != fixit.KindAuto {
		t.Fatalf("after a not ready probe = state %q kind %q, %v", v.State, v.Kind, err)
	}

	info, err := rt.instanceInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	useProbeTransport(t, serveProbe(t, func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(rt.instanceResourceFrom(info))
	}))
	res, err = rt.fixitEngine().Apply(ctx, id, "tester", nil)
	if err != nil || res.Outcome != fixit.OutcomeFixed {
		t.Fatalf("apply after DNS = %q %q, %v", res.Outcome, res.Detail, err)
	}
	if got, _ := db.GetDashboardURL(ctx); got != "https://example.com" {
		t.Fatalf("dashboard url = %q", got)
	}
}

func TestDashboardHTTPSProbeRefusesOtherServers(t *testing.T) {
	rt, db := newProbeRouter(t)
	ctx := context.Background()
	setProbeDomain(t, db, "example.com")
	info, err := rt.instanceInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]http.HandlerFunc{
		"redirect to another host": func(w http.ResponseWriter, r *http.Request) {
			if r.Host == "example.com" {
				http.Redirect(w, r, "https://other.example.com/api/v1/instance", http.StatusFound)
				return
			}
			_ = json.NewEncoder(w).Encode(rt.instanceResourceFrom(info))
		},
		"another instance": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(instanceResource{InstanceID: "someone-else"})
		},
		"any 200 page": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html></html>")) },
	}
	for name, h := range cases {
		useProbeTransport(t, serveProbe(t, h))
		res, err := rt.fixitEngine().Apply(ctx, "settings.dashboard_url.https", "tester", nil)
		if err != nil || res.Outcome != fixit.OutcomeStillFailing {
			t.Errorf("%s: outcome %q, %v", name, res.Outcome, err)
		}
		if got, _ := db.GetDashboardURL(ctx); got != "" {
			t.Errorf("%s: saved %q", name, got)
		}
	}
}

func TestDashboardHTTPSSignatureIncludesTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	sig := func(domain string) string {
		setProbeDomain(t, db, domain)
		a, err := rt.dashboardHTTPSFix().Detect(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return fixit.Fingerprint("dashboard_url_https", a)
	}
	if sig("a.example.com") == sig("b.example.com") {
		t.Fatal("a new target must not share a fingerprint")
	}
}
