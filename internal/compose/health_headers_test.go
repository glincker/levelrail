package compose

import (
	"maps"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestExportedHealthHeadersImportBack(t *testing.T) {
	headers := map[string]string{"X-Probe": "a b", "Accept": "application/json"}
	for name, probe := range map[string]store.ServiceProbe{
		"wget":     {Path: "/ready", Headers: headers},
		"curl":     {Path: "/ready", Headers: headers, ExpectedStatus: "200-399"},
		"platform": {Path: "/ready", Headers: headers, ExpectedStatus: "204"},
	} {
		body := map[string]any{}
		exportHealth(body, store.DesiredService{Port: 8080, Health: &store.ServiceHealth{Readiness: &probe}})
		var got map[string]string
		if hc, ok := body["healthcheck"].(map[string]any); ok {
			got = headersFromArgv(hc["test"].([]string))
		} else {
			pp, ok := body["x-levelrail-healthcheck"]
			if !ok {
				t.Fatalf("%s: no health check exported", name)
			}
			p := exportPlatformProbe(probe, 0)
			h, err := resolvePlatformProbe("web", &p, 8080)
			if err != nil {
				t.Fatalf("%s: %v (%v)", name, err, pp)
			}
			got = h.Headers
		}
		if !maps.Equal(got, headers) {
			t.Errorf("%s: headers = %v, want %v", name, got, headers)
		}
	}
}

func TestHeadersFromArgvLeavesCredentialsOut(t *testing.T) {
	got := headersFromArgv([]string{"curl", "http://localhost/", "-H", "Authorization: Bearer x", "--header=X-Ok: 1"})
	if !maps.Equal(got, map[string]string{"X-Ok": "1"}) {
		t.Fatalf("headers = %v", got)
	}
}
