package cutoververify

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func TestTLSVersionsReportsAcceptedVersions(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	p := NetProber{Timeout: 3 * time.Second, HTTPSPort: port, allowNonPublic: true}
	rep := p.TLSVersions(context.Background(), "example.test", []string{net.ParseIP(u.Hostname()).String()})
	want := map[string]bool{"TLS 1.0": false, "TLS 1.1": false, "TLS 1.2": true, "TLS 1.3": true}
	if len(rep.Versions) != 4 {
		t.Fatalf("versions = %d, want 4", len(rep.Versions))
	}
	for _, v := range rep.Versions {
		if v.Accepted != want[v.Version] {
			t.Errorf("%s accepted = %v, want %v (%s)", v.Version, v.Accepted, want[v.Version], v.Error)
		}
		if v.Accepted && v.Cipher == "" {
			t.Errorf("%s has no cipher", v.Version)
		}
	}
	if len(rep.Chain) == 0 {
		t.Error("expected a presented chain")
	}
}
