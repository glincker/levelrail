package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cutoververify"
)

func TestDomainTLSReportReusesRecentProbes(t *testing.T) {
	t.Setenv(envTLSReportCacheTTL, "1h")
	rt, cookie := diagnoseRouter(t)
	var lookups atomic.Int32
	rt.lookupHost = func(_ context.Context, host string) ([]string, error) {
		if host == "far.example.com" {
			lookups.Add(1)
		}
		return nil, errors.New("no such host")
	}
	read := func() {
		t.Helper()
		if code := trafficCall(t, rt, cookie, http.MethodGet, "/api/v1/domains/tls-report", &domainTLSReportResource{}); code != http.StatusOK {
			t.Fatalf("status = %d", code)
		}
	}
	read()
	read()
	if got := lookups.Load(); got != 1 {
		t.Fatalf("lookups inside the cache time = %d, want 1", got)
	}
	t.Setenv(envTLSReportCacheTTL, "1ns")
	read()
	if got := lookups.Load(); got != 2 {
		t.Fatalf("lookups after the cache time = %d, want 2", got)
	}
}

func TestTLSReportCacheSharesProbes(t *testing.T) {
	var c tlsReportCache
	var probes atomic.Int32
	probe := func(ctx context.Context, _ string) cutoververify.TLSVersionReport {
		probes.Add(1)
		if ctx.Err() != nil {
			t.Error("probe started with a dead context")
		}
		return cutoververify.TLSVersionReport{Versions: []cutoververify.TLSVersionResult{{Version: "TLS 1.3", Accepted: true}}}
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if rep := c.get(gone, "a.example.com", time.Hour, probe); len(rep.Versions) != 0 || probes.Load() != 0 {
		t.Fatalf("a caller that left started a probe: %+v", rep)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rep := c.get(t.Context(), "a.example.com", time.Hour, probe); len(rep.Versions) != 1 {
				t.Errorf("report = %+v", rep)
			}
		}()
	}
	wg.Wait()
	if got := probes.Load(); got != 1 {
		t.Fatalf("probes = %d, want 1 for concurrent callers", got)
	}
}

func TestDomainTLSReportCoversOnlyOwnedDomains(t *testing.T) {
	rt, cookie := diagnoseRouter(t)
	rt.lookupHost = func(context.Context, string) ([]string, error) { return nil, errors.New("no such host") }
	var rep domainTLSReportResource
	if code := trafficCall(t, rt, cookie, http.MethodGet, "/api/v1/domains/tls-report", &rep); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	found := false
	for _, row := range rep.Domains {
		if row.App == "" || row.Status != "unknown" {
			t.Errorf("row = %+v", row)
		}
		found = found || row.Domain == "far.example.com"
	}
	if !found {
		t.Fatalf("owned domain missing: %+v", rep.Domains)
	}
}
