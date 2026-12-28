package api

import (
	"context"
	"net/http"
	"runtime"

	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type macReadinessCheck struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

type macReadinessResource struct {
	Applies bool                `json:"applies"`
	Checks  []macReadinessCheck `json:"checks"`
}

func (rt *Router) registerMacReadinessRoutes(mux *http.ServeMux) {
	// ref: 8e4f35e44ebc
	// Reads the power, encryption and login settings of the control plane Mac. Changes nothing.
	mux.HandleFunc("GET /api/v1/system/mac-readiness", rt.requireAbility(AbilityRoot, rt.handleMacReadiness))
}

func (rt *Router) handleMacReadiness(w http.ResponseWriter, r *http.Request) {
	res := macReadinessResource{Applies: runtime.GOOS == "darwin", Checks: []macReadinessCheck{}}
	if !res.Applies {
		writeJSON(w, http.StatusOK, res)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyMacProbeTimeout))
	defer cancel()
	checks, err := macosrt.HostReadiness(ctx)
	if err != nil {
		rt.internalError(w, "api: mac readiness failed", err)
		return
	}
	for _, c := range checks {
		res.Checks = append(res.Checks, macReadinessCheck(c))
	}
	writeJSON(w, http.StatusOK, res)
}
