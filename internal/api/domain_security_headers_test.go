package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/domaindoctor"
)

func TestDomainSecurityHeaderReport_GivesUpOnASilentServerAndReusesTheResult(t *testing.T) {
	t.Setenv(envDomainDoctorProbeTimeout, "100ms")
	t.Setenv(envSecurityHeadersCacheTTL, "1h")
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	domain := strings.TrimPrefix(srv.URL, "https://")
	t.Cleanup(func() { securityHeaderReports.invalidate(domain) })

	// The outer limit only keeps a broken timeout from hanging the test.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for range 2 {
		if rep := domainSecurityHeaderReport(ctx, srv.Client(), domain); rep.Reason != domaindoctor.SecurityHeadersUnreachable {
			t.Fatalf("report = %+v, want reason %q", rep, domaindoctor.SecurityHeadersUnreachable)
		}
	}
	if ctx.Err() != nil {
		t.Fatal("the probe timeout did not end the request")
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("server was asked %d times, want 1", n)
	}
}

func TestDomainSecurityHeaderReport_DoesNotKeepACancelledCheck(t *testing.T) {
	t.Setenv(envSecurityHeadersCacheTTL, "1h")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	domain := strings.TrimPrefix(srv.URL, "https://")
	t.Cleanup(func() { securityHeaderReports.invalidate(domain) })

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	domainSecurityHeaderReport(gone, srv.Client(), domain)
	if rep := domainSecurityHeaderReport(context.Background(), srv.Client(), domain); rep.Reason != "" || rep.Status != http.StatusNoContent {
		t.Errorf("report = %+v, want a fresh 204 after a cancelled caller", rep)
	}
}
