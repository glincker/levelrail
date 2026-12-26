package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSelftestDomainStep(t *testing.T) {
	domain, state := "", "pass"
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/v1/settings/ingress/https", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"domain": domain})
	})
	mux.HandleFunc("GET /api/v1/doctor/reachability", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"ports": []any{}})
	})
	mux.HandleFunc("POST /api/v1/domains/{domain}/diagnose", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"checks": []map[string]any{{"title": "DNS record", "state": state}}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := cliCall{client: apiclient.NewClient(srv.URL, "t")}
	step := func() selftestResult {
		return runSelftest(context.Background(), []selftestStep{selftestDomainStep(c, selftestOptions{prog: "lr"})}).Steps[0]
	}
	if got := step(); got.Status != selftestSkipped {
		t.Fatalf("no domain: %+v", got)
	}
	domain = "dash.example.com"
	if got := step(); got.Status != selftestPass {
		t.Fatalf("healthy: %+v", got)
	}
	state = "fail"
	if got := step(); got.Status != selftestFail || !strings.Contains(got.Detail, "DNS record") {
		t.Fatalf("broken: %+v", got)
	}
}
