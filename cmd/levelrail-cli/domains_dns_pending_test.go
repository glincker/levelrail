package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_DomainsDNSListPending_LeavesReadyDomainsOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/domains" {
			_, _ = w.Write([]byte(`[{"domain":"shop.example.com"},{"domain":"ok.example.com"}]`))
			return
		}
		ready := strings.Contains(r.URL.Path, "ok.example.com")
		rep := diagnoseReport(ready)
		if ready {
			rep.Records[0].Name = "ok.example.com"
		}
		_ = json.NewEncoder(w).Encode(rep)
	}))
	defer srv.Close()
	stdout, _ := runCLIExpectOK(t, []string{"domains", "dns", "list", "--pending", "--api-url", srv.URL})
	if !strings.Contains(stdout, "\t300\tIN\tA\t203.0.113.7") || strings.Contains(stdout, "ok.example.com") {
		t.Errorf("stdout = %q", stdout)
	}
}
