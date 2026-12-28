package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

type deployBudgetStore interface {
	GetAppDeployBudget(ctx context.Context, app string) (int64, error)
	SetAppDeployBudget(ctx context.Context, app string, seconds int64) error
}

type deployBudgetResource struct {
	App string `json:"app"`
	// BudgetSeconds is 0 when the app has no budget.
	BudgetSeconds int64 `json:"budget_seconds"`
}

type deployBudgetRequest struct {
	BudgetSeconds *int64 `json:"budget_seconds"`
}

func (rt *Router) deployBudgetFor(w http.ResponseWriter, r *http.Request) (deployBudgetStore, string, bool) {
	// ref: f9000a0f0885
	name := r.PathValue("name")
	st, ok := rt.apps.(deployBudgetStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "deploy budgets are not available")
		return nil, name, false
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
		} else {
			rt.internalError(w, "api: deploy budget: load app failed", err, slog.String("name", name))
		}
		return nil, name, false
	}
	return st, name, true
}

// handleGetDeployBudget returns the app's deploy time budget in seconds, 0 when off.
func (rt *Router) handleGetDeployBudget(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.deployBudgetFor(w, r)
	if !ok {
		return
	}
	seconds, err := st.GetAppDeployBudget(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: deploy budget: load failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, deployBudgetResource{App: name, BudgetSeconds: seconds})
}

// handlePutDeployBudget sets the budget; 0 turns it off.
func (rt *Router) handlePutDeployBudget(w http.ResponseWriter, r *http.Request) {
	st, name, ok := rt.deployBudgetFor(w, r)
	if !ok {
		return
	}
	var req deployBudgetRequest
	// The upper bound keeps the value representable in milliseconds.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BudgetSeconds == nil || *req.BudgetSeconds < 0 || *req.BudgetSeconds > math.MaxInt64/1000 {
		writeError(w, http.StatusBadRequest, "budget_seconds is required and cannot be negative")
		return
	}
	if err := st.SetAppDeployBudget(r.Context(), name, *req.BudgetSeconds); err != nil {
		rt.internalError(w, "api: deploy budget: save failed", err, slog.String("name", name))
		return
	}
	title, detail := "Deploy time budget removed", ""
	if *req.BudgetSeconds > 0 {
		title, detail = "Deploy time budget set", fmt.Sprintf("%d seconds", *req.BudgetSeconds)
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: title, Detail: detail})
	writeJSON(w, http.StatusOK, deployBudgetResource{App: name, BudgetSeconds: *req.BudgetSeconds})
}
