package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type secretLeakStore interface {
	ListSecretLeaks(ctx context.Context, app string, includeDismissed bool) ([]store.SecretLeak, error)
	DismissSecretLeak(ctx context.Context, app, id string, now time.Time) error
}

// secretLeakResource carries names, times and counts only: no value, hash or log text exists to return.
type secretLeakResource struct {
	ID          string     `json:"id"`
	App         string     `json:"app"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	Count       int64      `json:"count"`
	FirstSeen   time.Time  `json:"first_seen"`
	LastSeen    time.Time  `json:"last_seen"`
	DismissedAt *time.Time `json:"dismissed_at,omitempty"`
}

func (rt *Router) secretLeakStoreFor(w http.ResponseWriter, r *http.Request) (secretLeakStore, string, bool) {
	// ref: fbf1effb1a3d
	s, ok := rt.apps.(secretLeakStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "secret findings are not configured on this control plane")
		return nil, "", false
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return nil, "", false
		}
		rt.internalError(w, "api: secret leaks: load app", err)
		return nil, "", false
	}
	return s, name, true
}

func (rt *Router) handleListSecretLeaks(w http.ResponseWriter, r *http.Request) {
	s, name, ok := rt.secretLeakStoreFor(w, r)
	if !ok {
		return
	}
	leaks, err := s.ListSecretLeaks(r.Context(), name, r.URL.Query().Get("include_dismissed") == "true")
	if err != nil {
		rt.internalError(w, "api: list secret leaks failed", err)
		return
	}
	out := make([]secretLeakResource, 0, len(leaks))
	for _, l := range leaks {
		item := secretLeakResource{ID: l.ID, App: l.App, Kind: l.Kind, Name: l.Name, Count: l.Count, FirstSeen: l.FirstSeen, LastSeen: l.LastSeen}
		if !l.DismissedAt.IsZero() {
			item.DismissedAt = &l.DismissedAt
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

func (rt *Router) handleDismissSecretLeak(w http.ResponseWriter, r *http.Request) {
	s, name, ok := rt.secretLeakStoreFor(w, r)
	if !ok {
		return
	}
	if err := s.DismissSecretLeak(r.Context(), name, r.PathValue("id"), time.Now()); err != nil {
		if errors.Is(err, store.ErrSecretLeakNotFound) {
			writeError(w, http.StatusNotFound, "finding not found")
			return
		}
		rt.internalError(w, "api: dismiss secret leak failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
