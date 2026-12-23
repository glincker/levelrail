package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestObserveTunnelProbe(t *testing.T) {
	seen := &tunnelProbeSeen{}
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
