package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/hostdiag"
)

type hostHardeningResponse struct {
	Available bool                      `json:"available"`
	Report    *hostdiag.HardeningReport `json:"report,omitempty"`
	Plan      *hostdiag.HardeningPlan   `json:"plan,omitempty"`
}

// handleHostHardening handles GET /api/v1/security/host-hardening: the checks
// and a fix preview. Nothing on the host is changed.
func (rt *Router) handleHostHardening(w http.ResponseWriter, _ *http.Request) {
	// ref: 1eb1a303bb87
	if rt.sec.hardening == nil {
		writeJSON(w, http.StatusOK, hostHardeningResponse{})
		return
	}
	report := rt.sec.hardening()
	plan := hostdiag.PlanHardening(report)
	writeJSON(w, http.StatusOK, hostHardeningResponse{Available: true, Report: &report, Plan: &plan})
}
