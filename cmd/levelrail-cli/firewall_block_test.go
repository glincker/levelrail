package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func plainFirewallDeny(t *testing.T, seen *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = r.Header.Get("User-Agent")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("Access denied.\n"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFirewallBlock_GuidanceNamesFirewallNotToken(t *testing.T) {
	block := &apiError{StatusCode: http.StatusForbidden, Message: "Access denied.", Firewall: &apiclient.FirewallBlock{UserAgent: cliUserAgent()}}
	why, next, ok := statusGuidance("lrail", block, "")
	if !ok || !strings.Contains(why, "ingress firewall") || !strings.Contains(why, cliUserAgent()) || strings.Contains(why, "lacks the ability") {
		t.Fatalf("why = %q ok = %v, want the firewall cause with the User-Agent", why, ok)
	}
	if !strings.Contains(strings.Join(next, "\n"), "lrail firewall ingress") {
		t.Errorf("next = %v, want the firewall ingress command", next)
	}
	ability := &apiError{StatusCode: http.StatusForbidden, Message: "token lacks the required ability"}
	if why, _, _ := statusGuidance("lrail", ability, ""); strings.Contains(why, "firewall") {
		t.Errorf("a JSON ability refusal was explained as a firewall block: %q", why)
	}
	if j := newJSONError(block); j.Code != errCodeForbidden || !strings.Contains(j.Hint, "firewall") {
		t.Errorf("json error = %+v, want the forbidden code with a firewall hint", j)
	}
}

func TestDoctorClient_FirewallBlockReported(t *testing.T) {
	srv := plainFirewallDeny(t, nil)
	deps, _ := doctorTestDeps(srv, nil)
	for _, token := range []string{doctorTestToken, ""} {
		in := doctorTestInput(srv.URL)
		in.Token = token
		c := checkByID(t, runDoctorClientChecks(context.Background(), in, deps), "api")
		if c.Status != doctorFail || !strings.Contains(c.Message, "ingress firewall") || !strings.Contains(c.Why, cliUserAgent()) {
			t.Errorf("token %v: api check = %+v, want a firewall block naming the User-Agent", token != "", c)
		}
	}
}

func TestFunctionInvokeClient_SendsUserAgent(t *testing.T) {
	var seen string
	srv := plainFirewallDeny(t, &seen)
	hc := functionInvokeClient(true)
	resp, err := hc.Get(srv.URL) //nolint:noctx // test request to a local server
	if err != nil {
		t.Fatalf("insecure invoke against a self-signed server: %v", err)
	}
	_ = resp.Body.Close()
	if seen != cliUserAgent() || !strings.HasPrefix(seen, "levelrail-cli/") {
		t.Errorf("User-Agent = %q, want %q", seen, cliUserAgent())
	}
	if _, err := functionInvokeClient(false).Get(srv.URL); err == nil { //nolint:noctx,bodyclose // the TLS check must fail first
		t.Error("the default client accepted a self-signed certificate")
	}
}
