package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A tool server that asks for a write is refused by the base, even with a root token.
func TestMCPInprocTransport_ReadOnlyRefusesWrites(t *testing.T) {
	rt, _ := newTestRouter(t)
	handler := rt.Handler()
	mux := http.NewServeMux()
	rt.registerCoreRoutes(mux)
	rt.registerAgentRoutes(mux)
	rt.registerV2Routes(mux)
	rt.registerPlatformRoutes(mux)
	rt.registerStorageRoutes(mux)
	rt.registerImageRoutes(mux)
	rt.registerIaCRoutes(mux)
	rt.registerBuildPerformanceRoutes(mux)
	tok := mintAgent(t, rt, "root", []string{AbilityRoot}, agentIdentity{})
	transport := &mcpInprocTransport{
		inner: handler, origin: httptest.NewRequest(http.MethodPost, mcpHTTPPath, nil),
		maxResponse: mcpHTTPDefaultResponse, timeout: time.Minute,
		routes: mux,
	}
	do := func(method, path, payload string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), method, mcpHTTPInternalHost+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		res, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	const refused = "this connection is read only"
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/apps", `{}`},
		{http.MethodDelete, "/api/v1/apps/web", ""},
		{http.MethodPost, "/api/v1/apps/web/domains/demo.example.com/go-live", `{}`},
		{http.MethodPost, "/api/v1/images/gc", `{}`},
		{http.MethodPost, "/api/v1/images/gc", `{"dry_run":true,"DRY_RUN":false}`},
		{http.MethodPost, "/api/v1/builds/cache/prune", `{"apply":true}`},
		{http.MethodPost, "/api/v1/import/k8s/cluster/x", `{}`},
		// No ability gate runs here, so the transport itself must refuse it.
		{http.MethodPost, "/api/v1/auth/login", `{}`},
		{http.MethodPost, "/api/v1/storage/buckets/x/presign", `{"key":"a","method":"PUT"}`},
	} {
		if code, body := do(c.method, c.path, c.body); code != http.StatusForbidden || !strings.Contains(body, refused) {
			t.Errorf("%s %s %s = %d %s, want the read-only refusal", c.method, c.path, c.body, code, body)
		}
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/apps", ""},
		{http.MethodPost, "/api/v1/apps/web/domains/go-live/plan", `{}`},
		{http.MethodPost, "/api/v1/images/gc", `{"dry_run":true}`},
		{http.MethodPost, "/api/v1/builds/cache/prune", `{"apply":false}`},
		{http.MethodPost, "/api/v1/import/k8s/cluster/x?dry_run=true", `{}`},
	} {
		if code, body := do(c.method, c.path, c.body); strings.Contains(body, refused) {
			t.Errorf("%s %s %s = %d %s, want the normal access check", c.method, c.path, c.body, code, body)
		}
	}
}

// The address budget holds however many made up tokens a caller tries.
func TestMCPHTTP_FailedAuthBudgetPerAddress(t *testing.T) {
	mcpEnabled(t)
	rt, _ := newTestRouter(t)
	h := rt.Handler()
	for i := range 2000 {
		if rec := mcpPost(rt, h, fmt.Sprintf("made-up-%d-token", i), mcpListBody, nil); rec.Code == http.StatusTooManyRequests {
			return
		}
	}
	t.Fatal("made up tokens were never throttled")
}

// A proxy on the same host dials loopback with the public Host.
func TestMCPHTTP_LoopbackDialWithPublicHost(t *testing.T) {
	mcpEnabled(t)
	rt, _ := newTestRouter(t)
	tok := mintAgent(t, rt, "r", []string{AbilityRead}, agentIdentity{})
	srv := httptest.NewServer(rt.Handler())
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+mcpHTTPPath, strings.NewReader(mcpListBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "levelrail.example.com"
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.StatusCode)
	}
}
