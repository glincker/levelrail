package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

const (
	startAfterStateOK      = "ok"
	startAfterStateStopped = "stopped"
	startAfterStateMissing = "missing"
)

type startAfterStore interface {
	GetStartAfter(ctx context.Context, app string) ([]startorder.Ref, error)
	SetStartAfter(ctx context.Context, app string, refs []startorder.Ref) error
}

type startAfterEntry struct {
	Ref   string `json:"ref"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	State string `json:"state,omitempty"`
	// Engine is set for a database, so the dashboard can show its logo.
	Engine string `json:"engine,omitempty"`
}

type startAfterResource struct {
	App            string            `json:"app"`
	StartAfter     []startAfterEntry `json:"start_after"`
	TimeoutSeconds int               `json:"timeout_seconds"`
}

type setStartAfterRequest struct {
	StartAfter []string `json:"start_after"`
}

// loadStartAfterApp writes the failure itself, so callers only see apps that exist.
func (rt *Router) loadStartAfterApp(w http.ResponseWriter, r *http.Request) (string, startAfterStore, bool) {
	// ref: af310220f684
	name := r.PathValue("name")
	st, ok := rt.apps.(startAfterStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "start-after is not available")
		return "", nil, false
	}
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return "", nil, false
	} else if err != nil {
		rt.internalError(w, "api: start-after: load app", err, slog.String("name", name))
		return "", nil, false
	}
	return name, st, true
}

// startAfterEntry describes one reference; found is false when the caller may
// not see the target or it does not exist.
func (rt *Router) startAfterEntries(r *http.Request, refs []startorder.Ref) (entries []startAfterEntry, unknown []string, err error) {
	canReadApp, _, err := rt.callerAppAccess(r, AbilityRead)
	if err != nil {
		return nil, nil, err
	}
	canReadDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, nil, err
	}
	var services []store.DesiredService
	if slices.ContainsFunc(refs, func(ref startorder.Ref) bool { return ref.Kind == startorder.KindApp }) {
		if services, err = rt.apps.ListDesiredServices(r.Context()); err != nil {
			return nil, nil, err
		}
	}
	entries = make([]startAfterEntry, 0, len(refs))
	for _, ref := range refs {
		e := startAfterEntry{Ref: ref.String(), Kind: string(ref.Kind), Name: ref.Name}
		switch {
		case ref.Kind == startorder.KindDatabase && canReadDB(ref.Name) && rt.databases != nil:
			db, err := rt.databases.GetDesiredDatabase(r.Context(), ref.Name)
			switch {
			case errors.Is(err, store.ErrDatabaseNotFound):
				e.State = startAfterStateMissing
			case err != nil:
				return nil, nil, err
			case db.Suspended:
				e.State, e.Engine = startAfterStateStopped, db.Engine
			default:
				e.State, e.Engine = startAfterStateOK, db.Engine
			}
		case ref.Kind == startorder.KindApp && rt.canReadDeploymentApp(r.Context(), canReadApp, ref.Name):
			e.State = startAfterStateMissing
			var members []store.DesiredService
			for _, s := range services {
				if s.Name == ref.Name || s.AppID == ref.Name {
					members = append(members, s)
				}
			}
			if len(members) > 0 {
				e.State = startAfterStateOK
				if slices.ContainsFunc(members, func(s store.DesiredService) bool { return s.Suspended }) {
					e.State = startAfterStateStopped
				}
			}
		}
		if e.State == "" || e.State == startAfterStateMissing {
			unknown = append(unknown, e.Ref)
		}
		entries = append(entries, e)
	}
	return entries, unknown, nil
}

func (rt *Router) writeStartAfter(w http.ResponseWriter, r *http.Request, name string, entries []startAfterEntry) {
	out := startAfterResource{App: name, StartAfter: entries}
	if rt.runtimeSettings != nil {
		out.TimeoutSeconds = int(rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyAppsStartAfterTimeout).Seconds())
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetAppStartAfter returns the apps and databases this app waits for, with their state.
//
// GET /api/v1/apps/{name}/start-after
func (rt *Router) handleGetAppStartAfter(w http.ResponseWriter, r *http.Request) {
	name, st, ok := rt.loadStartAfterApp(w, r)
	if !ok {
		return
	}
	refs, err := st.GetStartAfter(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get start-after", err, slog.String("name", name))
		return
	}
	entries, _, err := rt.startAfterEntries(r, refs)
	if err != nil {
		rt.internalError(w, "api: get start-after: describe", err, slog.String("name", name))
		return
	}
	rt.writeStartAfter(w, r, name, entries)
}

// handleSetAppStartAfter replaces what the app starts after; an empty list clears it and a cycle is refused.
//
// PUT /api/v1/apps/{name}/start-after
func (rt *Router) handleSetAppStartAfter(w http.ResponseWriter, r *http.Request) {
	name, st, ok := rt.loadStartAfterApp(w, r)
	if !ok {
		return
	}
	var req setStartAfterRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	refs, err := startorder.ParseAll(req.StartAfter)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	entries, unknown, err := rt.startAfterEntries(r, refs)
	if err != nil {
		rt.internalError(w, "api: set start-after: describe", err, slog.String("name", name))
		return
	}
	if len(unknown) > 0 {
		writeError(w, http.StatusBadRequest, "no such app or database: "+unknown[0])
		return
	}
	if err := st.SetStartAfter(r.Context(), name, refs); errors.Is(err, startorder.ErrCycle) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		rt.internalError(w, "api: set start-after", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	rt.writeStartAfter(w, r, name, entries)
}
