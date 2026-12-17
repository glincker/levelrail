package api

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

func servedLeaf(t *testing.T, names []string) *x509.Certificate {
	t.Helper()
	certPEM, _ := genLibraryPair(t, names, time.Now().Add(-time.Hour), time.Now().AddDate(0, 6, 0))
	block, _ := pem.Decode([]byte(certPEM))
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTLSServedMismatchAndRecovery(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, time.Now().Add(-time.Hour), time.Now().AddDate(0, 6, 0))
	block, _ := pem.Decode([]byte(certPEM))
	stored, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	if rec := do(http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM})); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}

	st := rt.tlsServed()
	st.health = &alerting.CertServedHealth{}
	served := servedLeaf(t, []string{"app.example.com"})
	st.dial = func(context.Context, string, string) ([]*x509.Certificate, error) {
		return []*x509.Certificate{served}, nil
	}
	rule := alerting.Rule{ID: "served", Kind: alerting.KindCertServedMismatch}
	cycle := func(want string) {
		t.Helper()
		res, err := rt.CheckTLSServed(context.Background())
		if err != nil || len(res.Hosts) != 1 || res.Hosts[0].Status != want {
			t.Fatalf("cycle = %+v %v, want %s", res.Hosts, err, want)
		}
		rule, _, _, err = alerting.EvaluateCertServed(context.Background(), st.health, rule, time.Now())
		if err != nil || rule.Firing != (want != tlsServedOK) {
			t.Fatalf("firing = %v %v for %s", rule.Firing, err, want)
		}
	}
	cycle(tlsServedMismatch)
	served = stored
	cycle(tlsServedOK)

	// Handlers are called directly so the test does not depend on route wiring.
	call := func(h http.HandlerFunc, method string) int {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(method, "/api/v1/tls/served", nil))
		return rec.Code
	}
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		if got := call(rt.handleRunTLSServed, http.MethodPost); got != want {
			t.Fatalf("run %d = %d, want %d", i, got, want)
		}
	}
	if got := call(rt.handleGetTLSServed, http.MethodGet); got != http.StatusOK {
		t.Fatalf("get = %d", got)
	}
}
