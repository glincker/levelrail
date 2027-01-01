package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_FirewallProtection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/firewall/protection" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules_enabled":3,"bot_protection":true,"open_ports":5,"host_firewall":{"supported":true,"backend":"ufw","active":true}}`))
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"firewall", "protection", "--api-url", srv.URL})
	for _, want := range []string{"on (ufw)", "rules enabled:   3", "bot protection:  on", "attack mode:     off", "open ports:      5"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lacks %q", out, want)
		}
	}
	out, _ = runCLIExpectOK(t, []string{"firewall", "protection", "--json", "--api-url", srv.URL})
	if !strings.Contains(out, `"rules_enabled"`) {
		t.Errorf("json output = %q", out)
	}
}
