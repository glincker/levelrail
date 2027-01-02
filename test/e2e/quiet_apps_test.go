package e2e

import (
	"net/http"
	"testing"
)

func TestQuietApps_Live(t *testing.T) {
	cp := startLiveCP(t)
	bare, routed, fresh := cp.name("quiet-bare"), cp.name("quiet-dom"), cp.name("quiet-new")
	// A ":pending" image records no deploy, so these two have never shipped.
	pending := "levelrail-test-none-" + cp.token + ":pending"
	cp.createApp(t, bare, map[string]any{"image": pending})
	cp.createApp(t, routed, map[string]any{"image": pending, "domains": []string{routed + ".example.test"}})
	cp.createApp(t, fresh, nil)
	cp.waitAppReady(t, fresh)

	var report struct {
		Days int `json:"days"`
		Apps []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"apps"`
	}
	cp.must(t, http.MethodGet, "/api/v1/apps-quiet?days=1", nil, &report)
	if report.Days != 1 {
		t.Errorf("days = %d, want 1", report.Days)
	}
	got := map[string][2]string{}
	for _, a := range report.Apps {
		got[a.Name] = [2]string{a.Status, a.Reason}
	}
	if want := [2]string{"unknown", "no_domain"}; got[bare] != want {
		t.Errorf("never deployed app without a domain = %v, want %v", got[bare], want)
	}
	if status := got[routed][0]; status != "quiet" && got[routed] != [2]string{"unknown", "no_telemetry"} {
		t.Errorf("never deployed app with a domain = %v, want quiet or unknown/no_telemetry", got[routed])
	}
	if entry, ok := got[fresh]; ok {
		t.Errorf("freshly deployed app is listed as quiet: %v", entry)
	}

	if code, body := cp.json(t, http.MethodGet, "/api/v1/apps-quiet?days=91", nil); code != http.StatusBadRequest {
		t.Errorf("days=91: status %d, want 400: %s", code, body)
	}
}
