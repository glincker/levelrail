// TestLoadBalancer_* closes docs/feature-status.md's e2e gap for the Load
// balancer feature: a real 2-replica app balanced by a real ingress
// Controller and embedded Caddy, real traffic spread across both real
// containers, a real admin-state drain, and the experimental gate itself,
// all over real HTTP. Out of scope: multi-node upstreams, the
// weighted/cookie/ip_hash algorithms, and probe classification under a
// real failing backend (internal/loadbalancer/status_test.go covers that
// against fakes).
package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/store"
)

// TestLoadBalancer_GateOff_Returns404 proves, over a real *api.Router, a
// real HTTP server and a real authenticated session, that the load
// balancer routes answer 404 with the experimental-disabled error shape
// while the LoadBalancer feature is off, and that the real handlers (not a
// gate stub) run once it is turned on. internal/api/experimental_gate_test.go
// already proves this against experimentalGateMiddleware directly; this
// closes the gap of proving it through the real wired router end to end.
// Needs no Docker or BuildKit, unlike this file's other live test.
func TestLoadBalancer_GateOff_Returns404(t *testing.T) {
	defer experimental.Reset()

	svcStore := openLiveStore(t)
	logger := discardTestLogger()
	b := &brand.Brand{Name: "E2E Test Platform", BinaryName: "e2e-test-platform"}
	registry := loadbalancer.NewRegistry()
	router := api.NewRouter(logger, b, svcStore, api.WithLoadBalancers(svcStore, registry, nil))
	ts := newE2ETestServer(t, router)

	const (
		username = "e2e-lb-gate-admin"
		password = "e2e-lb-gate-correct-horse" //nolint:gosec // test fixture credential, not a real secret
	)
	if err := api.BootstrapAdmin(context.Background(), svcStore, username, password); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	client := loginE2EClient(t, ts.URL, username, password)

	const gateAppName = "levelrail-test-e2e-lb-gate"
	if err := svcStore.SaveDesiredService(context.Background(), store.DesiredService{Name: gateAppName, Image: "img:v1", Port: 8080}); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	statusPath := "/api/v1/apps/" + gateAppName + "/loadbalancer/status"

	// Off: both routes answer 404 with the gate's own error shape, before
	// any handler-specific logic (app lookup, config lookup) ever runs.
	experimental.Set()
	for _, p := range []string{"/api/v1/loadbalancers", statusPath} {
		status, body := requestJSON(t, client, http.MethodGet, ts.URL+p, "")
		if status != http.StatusNotFound {
			t.Fatalf("%s off: status = %d, want %d, body = %s", p, status, http.StatusNotFound, body)
		}
		var gateErr struct {
			Code    string `json:"code"`
			Feature string `json:"feature"`
		}
		if err := json.Unmarshal(body, &gateErr); err != nil {
			t.Fatalf("%s off: decode body %s: %v", p, body, err)
		}
		if gateErr.Code != api.ExperimentalDisabledCode || gateErr.Feature != string(experimental.LoadBalancer) {
			t.Errorf("%s off: body = %+v, want code %q feature %q", p, gateErr, api.ExperimentalDisabledCode, experimental.LoadBalancer)
		}
	}

	// On: the real handlers run. The list route always answers 200; the
	// per-app status route legitimately 404s for a reason that has
	// nothing to do with the gate (no load balancer configured yet for
	// gateAppName), so this configures one first and expects a real 200
	// Pending response, proving the real handler ran rather than the gate
	// stub.
	experimental.Set(experimental.LoadBalancer)

	status, body := requestJSON(t, client, http.MethodGet, ts.URL+"/api/v1/loadbalancers", "")
	if status != http.StatusOK {
		t.Fatalf("list on: status = %d, want %d, body = %s", status, http.StatusOK, body)
	}

	status, body = requestJSON(t, client, http.MethodPut, ts.URL+"/api/v1/apps/"+gateAppName+"/loadbalancer", `{"algorithm":"round_robin"}`)
	if status != http.StatusOK {
		t.Fatalf("PUT loadbalancer on: status = %d, want %d, body = %s", status, http.StatusOK, body)
	}

	status, body = requestJSON(t, client, http.MethodGet, ts.URL+statusPath, "")
	if status != http.StatusOK {
		t.Fatalf("status on: status = %d, want %d, body = %s", status, http.StatusOK, body)
	}
	var st loadbalancer.Status
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatalf("status on: decode body %s: %v", body, err)
	}
	if st.Reason != "Pending" {
		t.Errorf("status on: Reason = %q, want %q (no reconcile pass has observed this balancer yet)", st.Reason, "Pending")
	}
}
