package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/resourceadvisor"
)

func TestAdvisorApplyAllFailureExitsAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/apply") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.AdvisorFindings{Findings: []apiclient.AdvisorFinding{{
			Finding:   resourceadvisor.Finding{ID: "idle_app:app:web", Kind: resourceadvisor.KindIdleApp},
			Appliable: true, CanApply: true,
		}}})
	}))
	defer srv.Close()
	runCLIExpectAPIError(t, []string{"advisor", "apply", "--all", "--kind", "idle", "--yes", "--api-url", srv.URL})
}
