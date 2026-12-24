package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type secretLeakStore interface {
	ListSecretLeaks(ctx context.Context, app string, includeDismissed bool) ([]store.SecretLeak, error)
	DismissSecretLeak(ctx context.Context, app, id string, now time.Time) error
	ResolveSecretLeak(ctx context.Context, app, id string, since time.Time) error
}

// SecretLeakChecker stores the hits still held in memory, so the findings of app are complete since a time.
type SecretLeakChecker interface {
	Confirm(ctx context.Context, app string, since time.Time) error
}

// SetSecretLeakChecker lets a finding be closed as resolved.
func (rt *Router) SetSecretLeakChecker(c SecretLeakChecker) { rt.secretLeakChecker.Store(&c) }

const (
	codeLeakSeenAgain  = "secret_seen_again"
	codeLeakUnchecked  = "secret_leaks_unchecked"
	leakConfirmTimeout = 5 * time.Second
)

// dismissSecretLeakRequest is optional. With ResolvedSince the finding closes only if the secret was not
// logged after that time, and any later hit reopens it.
type dismissSecretLeakRequest struct {
	ResolvedSince *time.Time `json:"resolved_since"`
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
	var req dismissSecretLeakRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	id, now := r.PathValue("id"), time.Now()
	if req.ResolvedSince != nil {
		rt.resolveSecretLeak(w, r, s, name, id, *req.ResolvedSince, now)
		return
	}
	if err := s.DismissSecretLeak(r.Context(), name, id, now); err != nil {
		if errors.Is(err, store.ErrSecretLeakNotFound) {
			writeError(w, http.StatusNotFound, "finding not found")
			return
		}
		rt.internalError(w, "api: dismiss secret leak failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) resolveSecretLeak(w http.ResponseWriter, r *http.Request, s secretLeakStore, app, id string, since, now time.Time) {
	if since.After(now) || since.Unix() <= 0 {
		writeError(w, http.StatusBadRequest, "resolved_since must be a time in the past")
		return
	}
	checker := rt.secretLeakChecker.Load()
	if checker == nil {
		writeCodedError(w, http.StatusServiceUnavailable, codeLeakUnchecked, "secret detection is not running, so the finding stays open")
		return
	}
	// The hits leave memory here, so a caller that hangs up must not stop them from being stored.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), leakConfirmTimeout)
	defer cancel()
	if err := (*checker).Confirm(ctx, app, since); err != nil {
		rt.logger.Warn("api: confirm secret leaks failed", slog.String("name", app), slog.String("error", err.Error()))
		writeCodedError(w, http.StatusServiceUnavailable, codeLeakUnchecked, "the app's logs could not be checked for the secret (detection is off or hits were dropped), so the finding stays open")
		return
	}
	switch err := s.ResolveSecretLeak(ctx, app, id, since); {
	case errors.Is(err, store.ErrSecretLeakNotFound):
		writeError(w, http.StatusNotFound, "finding not found")
	case errors.Is(err, store.ErrSecretLeakSeenAgain):
		writeCodedError(w, http.StatusConflict, codeLeakSeenAgain, "the secret was printed again after that time, so the finding stays open")
	case err != nil:
		rt.internalError(w, "api: resolve secret leak failed", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
