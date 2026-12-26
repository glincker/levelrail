package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_CloudflareTunnel_SetNext(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(cloudflareTunnelResource{Enabled: enabled, HasToken: true})
		}))

		stdout, _ := runCLIExpectOK(t, []string{"cloudflare-tunnel", "set", "--cf-tunnel-token", "t", "--api-url", srv.URL})
		srv.Close()

		if got := strings.Contains(stdout, "cloudflare-tunnel routes\n"); got != enabled {
			t.Errorf("enabled=%v stdout = %q", enabled, stdout)
		}
	}
}
