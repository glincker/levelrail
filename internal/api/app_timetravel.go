package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// timeTravelInputs loads the revisions and deploy attempts one time-travel
// request composes. It writes the error response itself and reports ok.
func (rt *Router) timeTravelInputs(w http.ResponseWriter, r *http.Request, name string) (revs []store.AppConfigRevision, attempts []store.DeployAttempt, ok bool) {
	// ref: 35583c0ea413
	s := rt.configRevisions()
	if s == nil {
		writeError(w, http.StatusNotImplemented, "config history is not supported by this store")
		return nil, nil, false
	}
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, false
	} else if err != nil {
		rt.internalError(w, "api: time travel: load app failed", err, slog.String("name", name))
		return nil, nil, false
	}
	// Seed the baseline and any edit the hook has not recorded yet.
	rt.listConfigRevisions(r.Context(), name)
	revs, err := s.ListAppConfigRevisions(r.Context(), name, store.DefaultConfigRevisionsMax)
	if err != nil {
		rt.internalError(w, "api: time travel: list revisions failed", err, slog.String("name", name))
		return nil, nil, false
	}
	if rt.deployAttempts != nil {
		attempts, _ = rt.deployAttempts.ListDeployAttempts(r.Context(), name)
	}
	return revs, attempts, true
}

func parseTimeParam(w http.ResponseWriter, r *http.Request, key string, required bool) (time.Time, bool) {
	v := r.URL.Query().Get(key)
	if v == "" {
		if required {
			writeError(w, http.StatusBadRequest, key+" must be an RFC 3339 timestamp")
			return time.Time{}, false
		}
		return time.Now(), true
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		writeError(w, http.StatusBadRequest, key+" must be an RFC 3339 timestamp")
		return time.Time{}, false
	}
	return t, true
}

func writeNoHistory(w http.ResponseWriter) {
	writeCodedError(w, http.StatusNotFound, "no_history_at_time", "no recorded state at or before that time")
}

// handleAppAt returns the app's recorded state at the time in t.
// Env and secret values are never included.
func (rt *Router) handleAppAt(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	t, ok := parseTimeParam(w, r, "t", true)
	if !ok {
		return
	}
	revs, attempts, ok := rt.timeTravelInputs(w, r, name)
	if !ok {
		return
	}
	st, err := ttAt(name, revs, attempts, t)
	if errors.Is(err, errNoHistory) {
		writeNoHistory(w)
		return
	}
	if err != nil {
		rt.internalError(w, "api: time travel: compose state failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleAppDiff returns the typed difference between the app at from and at to.
// A missing to means now.
func (rt *Router) handleAppDiff(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	from, ok := parseTimeParam(w, r, "from", true)
	if !ok {
		return
	}
	to, ok := parseTimeParam(w, r, "to", false)
	if !ok {
		return
	}
	revs, attempts, ok := rt.timeTravelInputs(w, r, name)
	if !ok {
		return
	}
	a, errA := ttAt(name, revs, attempts, from)
	b, errB := ttAt(name, revs, attempts, to)
	if errors.Is(errA, errNoHistory) || errors.Is(errB, errNoHistory) {
		writeNoHistory(w)
		return
	}
	if errA != nil || errB != nil {
		rt.internalError(w, "api: time travel: compose diff failed", errors.Join(errA, errB), slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, ttCompare(a, b))
}

// handleAppAtRevert plans, or applies, a return to the config in force at t.
// It reuses the revision revert and is a dry run unless dry_run=false.
func (rt *Router) handleAppAtRevert(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return
	}
	t, ok := parseTimeParam(w, r, "t", true)
	if !ok {
		return
	}
	dryRun := true
	if v := r.URL.Query().Get("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "dry_run must be true or false")
			return
		}
		dryRun = b
	}
	revs, attempts, ok := rt.timeTravelInputs(w, r, name)
	if !ok {
		return
	}
	st, err := ttAt(name, revs, attempts, t)
	if errors.Is(err, errNoHistory) {
		writeNoHistory(w)
		return
	}
	if err != nil {
		rt.internalError(w, "api: time travel: compose state failed", err, slog.String("name", name))
		return
	}
	rt.revertToRevision(w, r, name, st.Revision.N, dryRun)
}
