package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type drillAssertionStore interface {
	GetDrillAssertion(ctx context.Context, database string) (store.DrillAssertion, bool, error)
	SetDrillAssertion(ctx context.Context, a store.DrillAssertion) error
}

type drillAssertionResource struct {
	Query    string `json:"query"`
	Op       string `json:"op"`
	Expected string `json:"expected,omitempty"`
}

func (rt *Router) drillAssertionTarget(w http.ResponseWriter, r *http.Request) (drillAssertionStore, *store.DesiredDatabase, bool) {
	// ref: e1c8d5ce50cc
	st, ok := rt.databases.(drillAssertionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "drill assertions are not available on this control plane")
		return nil, nil, false
	}
	desired, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return nil, nil, false
	}
	return st, desired, true
}

// handleGetDrillAssertion handles GET /api/v1/databases/{name}/drill-assertion.
func (rt *Router) handleGetDrillAssertion(w http.ResponseWriter, r *http.Request) {
	st, desired, ok := rt.drillAssertionTarget(w, r)
	if !ok {
		return
	}
	a, _, err := st.GetDrillAssertion(r.Context(), desired.Name)
	if err != nil {
		rt.internalError(w, "api: get drill assertion failed", err, slog.String("name", desired.Name))
		return
	}
	writeJSON(w, http.StatusOK, drillAssertionResource{Query: a.Query, Op: a.Op, Expected: a.Expected})
}

// handleSetDrillAssertion saves the query a restore drill must satisfy. An empty query removes it.
func (rt *Router) handleSetDrillAssertion(w http.ResponseWriter, r *http.Request) {
	var req drillAssertionResource
	if !decodeReq(w, r, &req) {
		return
	}
	st, desired, ok := rt.drillAssertionTarget(w, r)
	if !ok {
		return
	}
	a := store.DrillAssertion{Database: desired.Name, Query: strings.TrimSpace(req.Query), Op: req.Op, Expected: strings.TrimSpace(req.Expected)}
	if a.Query != "" {
		if !backup.AssertionEngineSupported(desired.Engine) {
			writeError(w, http.StatusBadRequest, "drill assertions support Postgres, MySQL and MariaDB, not "+desired.Engine)
			return
		}
		if err := backup.CheckAssertion(a); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := st.SetDrillAssertion(r.Context(), a); err != nil {
		rt.internalError(w, "api: set drill assertion failed", err, slog.String("name", desired.Name))
		return
	}
	rt.auditDatabaseAccess(r, "database.drill_assertion", desired.Name, a.Op, http.StatusOK)
	writeJSON(w, http.StatusOK, drillAssertionResource{Query: a.Query, Op: a.Op, Expected: a.Expected})
}
