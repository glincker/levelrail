package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/proxyroutes"
)

const proxyCheckPath = "/api/v1/system/proxy-integration/check"

func newProxyCheckEnv(t *testing.T, res proxyroutes.ProbeResult) (*proxyTestEnv, *[]proxyroutes.ProbeTarget) {
	t.Helper()
	env := newProxyTestEnv(t)
	env.rt.SetProxyRouteCheck(ingress.RouteCheck{Token: strings.Repeat("a", 32), Reply: strings.Repeat("b", 32)})
	targets := &[]proxyroutes.ProbeTarget{}
	env.rt.proxyIntegration.probe = func(_ context.Context, pt proxyroutes.ProbeTarget) proxyroutes.ProbeResult {
		*targets = append(*targets, pt)
		return res
	}
	env.rt.proxyIntegration.lookupIPs = func(_ context.Context, host string) ([]string, error) {
		switch host {
		case "edge.lan":
			return []string{"192.168.1.5"}, nil
		case "sneaky.example.com":
			return []string{"192.168.1.5", "169.254.169.254"}, nil
		}
		return nil, errors.New("no such host")
	}
	return env, targets
}

func checkProxy(t *testing.T, env *proxyTestEnv, body string) (int, proxyCheckResponse) {
	t.Helper()
	code, raw := env.do(t, http.MethodPost, proxyCheckPath, body)
	var res proxyCheckResponse
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("got %d %s", code, raw)
	}
	return code, res
}

func inUseProxy(t *testing.T, env *proxyTestEnv) proxyIntegrationResource {
	t.Helper()
	_, raw := env.do(t, http.MethodGet, "/api/v1/system/proxy-integration", "")
	var res proxyIntegrationResource
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func TestProxyCheckSavesInUseAndSwitchOffClearsIt(t *testing.T) {
	env, targets := newProxyCheckEnv(t, proxyroutes.ProbeResult{Reachable: true, StatusCode: 200, CertTrusted: true, Delivered: true})
	code, res := checkProxy(t, env, `{"provider":"caddy","address":"edge.lan"}`)
	if code != http.StatusOK || !res.OK || res.Domain != "app.example.com" {
		t.Fatalf("got %d %+v", code, res)
	}
	if len(*targets) != 1 || (*targets)[0].Address != "192.168.1.5:443" || (*targets)[0].Marker == nil {
		t.Fatalf("probe must dial the resolved address with the marker, got %+v", *targets)
	}
	got := inUseProxy(t, env)
	if got.Provider != "caddy" || got.InUse == nil || got.InUse.Address != "edge.lan:443" {
		t.Fatalf("not saved as in use: %q %+v", got.Provider, got.InUse)
	}
	if code, raw := env.do(t, http.MethodPut, "/api/v1/settings/proxy-integration", `{"integration":"off"}`); code != http.StatusOK {
		t.Fatalf("switch off: %d %s", code, raw)
	}
	if got := inUseProxy(t, env); got.Provider != "embedded" || got.InUse != nil {
		t.Errorf("still in use after switching back: %q %+v", got.Provider, got.InUse)
	}
}

func TestProxyCheckRefuses(t *testing.T) {
	tests := []struct {
		name, body, code string
	}{
		{"metadata address", `{"provider":"caddy","address":"169.254.169.254"}`, proxyCheckBlocked},
		{"name resolving to metadata", `{"provider":"caddy","address":"sneaky.example.com"}`, proxyCheckBlocked},
		{"unspecified address", `{"provider":"caddy","address":"0.0.0.0:443"}`, proxyCheckBlocked},
		{"url instead of host", `{"provider":"caddy","address":"https://edge.lan/x"}`, proxyCheckBadAddress},
		{"bad port", `{"provider":"caddy","address":"edge.lan:99999"}`, proxyCheckBadAddress},
		{"unknown provider", `{"provider":"squid","address":"edge.lan"}`, proxyCodeUnknownProvider},
		{"domain not routed", `{"provider":"caddy","address":"edge.lan","domain":"other.example.com"}`, proxyCheckNoDomain},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env, targets := newProxyCheckEnv(t, proxyroutes.ProbeResult{Delivered: true, Reachable: true})
			code, res := checkProxy(t, env, tc.body)
			if code < 400 || res.Code != tc.code {
				t.Fatalf("got %d %+v, want code %s", code, res, tc.code)
			}
			if len(*targets) != 0 {
				t.Errorf("dialed %+v", *targets)
			}
			if got := inUseProxy(t, env); got.InUse != nil {
				t.Errorf("saved %+v", got.InUse)
			}
		})
	}
}

func TestProxyCheckFailureCauses(t *testing.T) {
	dial := func(err error) proxyroutes.ProbeResult {
		return proxyroutes.ProbeResult{Err: "failed", Cause: &net.OpError{Op: "dial", Err: err}}
	}
	tests := []struct {
		name, address, code string
		res                 proxyroutes.ProbeResult
	}{
		{"dns", "nope.invalid", proxyCheckDNS, proxyroutes.ProbeResult{}},
		{"refused", "edge.lan", proxyCheckRefused, dial(syscall.ECONNREFUSED)},
		{"timeout", "edge.lan", proxyCheckTimeout, dial(context.DeadlineExceeded)},
		{"tls", "edge.lan", proxyCheckTLS, proxyroutes.ProbeResult{Err: "failed", Cause: errors.New("remote error: tls: internal error")}},
		{"proxy cannot reach us", "edge.lan", proxyCheckUpstream, proxyroutes.ProbeResult{StatusCode: 502}},
		{"proxy has no route", "edge.lan", proxyCheckNoRoute, proxyroutes.ProbeResult{StatusCode: 404, NoRoute: true}},
		{"someone else answers", "edge.lan", proxyCheckNotThisServer, proxyroutes.ProbeResult{Reachable: true, StatusCode: 200}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := newProxyCheckEnv(t, tc.res)
			code, res := checkProxy(t, env, `{"provider":"haproxy","address":"`+tc.address+`"}`)
			if code != http.StatusOK || res.OK || res.Code != tc.code || res.Message == "" {
				t.Fatalf("got %d %+v, want %s", code, res, tc.code)
			}
			if got := inUseProxy(t, env); got.InUse != nil {
				t.Errorf("a failed check saved %+v", got.InUse)
			}
		})
	}
}

func TestProxyCheckIsRateLimited(t *testing.T) {
	env, targets := newProxyCheckEnv(t, proxyroutes.ProbeResult{Reachable: true, StatusCode: 200})
	var code int
	var raw []byte
	for range defaultProxyCheckRate + 1 {
		code, raw = env.do(t, http.MethodPost, proxyCheckPath, `{"provider":"caddy","address":"edge.lan"}`)
	}
	if code != http.StatusTooManyRequests || !strings.Contains(string(raw), "retry") {
		t.Fatalf("got %d %s", code, raw)
	}
	if len(*targets) != defaultProxyCheckRate {
		t.Errorf("probes = %d", len(*targets))
	}
}

func TestProxyCheckRedirectLoopIsFixedByTrustingTheProxy(t *testing.T) {
	loop := proxyroutes.ProbeResult{Reachable: true, StatusCode: 308, Location: "https://app.example.com:28443/"}
	env, _ := newProxyCheckEnv(t, loop)
	const body = `{"provider":"haproxy","address":"edge.lan"}`
	if _, res := checkProxy(t, env, body); res.Code != proxyCheckRedirectLoop {
		t.Fatalf("got %+v", res)
	}
	if code, raw := env.do(t, http.MethodPut, "/api/v1/settings/ingress", `{"tls_terminated_upstream":true}`); code != http.StatusOK {
		t.Fatalf("fix: %d %s", code, raw)
	}
	// With the setting already on, the same answer is somebody else's redirect.
	if _, res := checkProxy(t, env, body); res.Code != proxyCheckNotThisServer {
		t.Fatalf("got %+v", res)
	}
}

func TestProxyCheckOtherRedirectsAreNotALoop(t *testing.T) {
	for _, location := range []string{"https://other.example.com/", "https://app.example.com/login", "http://app.example.com/", ""} {
		env, _ := newProxyCheckEnv(t, proxyroutes.ProbeResult{Reachable: true, StatusCode: 302, Location: location})
		if _, res := checkProxy(t, env, `{"provider":"haproxy","address":"edge.lan"}`); res.Code != proxyCheckNotThisServer {
			t.Errorf("%q: got %+v", location, res)
		}
	}
}
