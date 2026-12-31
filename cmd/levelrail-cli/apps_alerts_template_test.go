package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsAlertsTemplateList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/alert-templates" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]apiclient.AlertTemplateProfile{
			{Profile: "web", Rules: []apiclient.AlertTemplateRule{{Name: "crash loop", Description: "restarts repeatedly"}}},
			{Profile: "worker", Rules: []apiclient.AlertTemplateRule{{Name: "cpu", Description: "cpu stays high"}}},
		})
	}))
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"apps", "alerts", "template", "--list", "--token", "t", "--api-url", srv.URL})
	for _, want := range []string{"web", "restarts repeatedly", "worker", "cpu stays high"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q: %q", want, stdout)
		}
	}
}
