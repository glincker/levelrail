package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeUpstreamTLS(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	secure, plain := httptest.NewTLSServer(ok), httptest.NewServer(ok)
	t.Cleanup(secure.Close)
	t.Cleanup(plain.Close)

	got := probeUpstreamTLS(t.Context(), secure.Listener.Addr().String(), "app.example.com")
	if !got.Checked || !got.SpeaksHTTPS || got.CertTrusted {
		t.Errorf("self-signed: %+v", got)
	}
	got = probeUpstreamTLS(t.Context(), plain.Listener.Addr().String(), "app.example.com")
	if !got.Checked || got.SpeaksHTTPS {
		t.Errorf("plain http: %+v", got)
	}
}
