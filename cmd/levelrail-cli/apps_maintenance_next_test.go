package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsMaintenanceSetPrintsOffCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AppMaintenanceResource{App: "web", Enabled: true, Total: 1, Active: 1})
	}))
	defer srv.Close()

	const hint = "apps maintenance clear web"
	stdout, _ := runCLIExpectOK(t, []string{"apps", "maintenance", "set", "web", "--for", "1h", "--api-url", srv.URL})
	if !strings.Contains(stdout, hint) {
		t.Errorf("stdout = %q, want %q", stdout, hint)
	}
	for _, args := range [][]string{
		{"apps", "maintenance", "set", "web", "--for", "1h", "--json", "--api-url", srv.URL},
		{"apps", "maintenance", "show", "web", "--api-url", srv.URL},
	} {
		if out, _ := runCLIExpectOK(t, args); strings.Contains(out, hint) {
			t.Errorf("%v: stdout = %q, want no off hint", args, out)
		}
	}
}
