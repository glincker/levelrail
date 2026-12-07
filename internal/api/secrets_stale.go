package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// staleSecretLister is the optional listing surface behind GET /api/v1/secrets/stale;
// *store.DB satisfies it next to StaleSecretCounter.
type staleSecretLister interface {
	ListStaleSecrets(ctx context.Context, cutoff time.Time, limit int) ([]store.StaleSecret, error)
}

const (
	staleSecretsDefaultLimit = 200
	staleSecretsMaxLimit     = 1000
)

type staleSecretResource struct {
	Scope     string `json:"scope"`
	Owner     string `json:"owner"`
	Key       string `json:"key"`
	UpdatedAt string `json:"updated_at"`
	AgeDays   int    `json:"age_days"`
}

type staleSecretsResponse struct {
	MaxAgeDays int                   `json:"max_age_days"`
	Total      int                   `json:"total"`
	Items      []staleSecretResource `json:"items"`
}

// handleStaleSecrets handles GET /api/v1/secrets/stale (AbilityRoot): secrets
// older than the rotation warning age, names and set times only, never values.
func (rt *Router) handleStaleSecrets(w http.ResponseWriter, r *http.Request) {
	// ref: 08672a57c074
	lister, ok := rt.staleSecretCounter.(staleSecretLister)
	if !ok {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	limit := staleSecretsDefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > staleSecretsMaxLimit {
			writeError(w, http.StatusBadRequest, "limit must be between 1 and "+strconv.Itoa(staleSecretsMaxLimit))
			return
		}
		limit = n
	}
	age := rt.effectiveSecretRotationWarnAge()
	now := time.Now().UTC()
	cutoff := now.Add(-age)
	total, err := rt.staleSecretCounter.CountStaleSecrets(r.Context(), cutoff)
	if err != nil {
		rt.internalError(w, "api: count stale secrets failed", err)
		return
	}
	rows, err := lister.ListStaleSecrets(r.Context(), cutoff, limit)
	if err != nil {
		rt.internalError(w, "api: list stale secrets failed", err)
		return
	}
	out := make([]staleSecretResource, len(rows))
	for i, s := range rows {
		out[i] = staleSecretResource{Scope: s.Scope, Owner: s.Owner, Key: s.Key, UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339), AgeDays: int(now.Sub(s.UpdatedAt) / hygieneDay)}
	}
	writeJSON(w, http.StatusOK, staleSecretsResponse{MaxAgeDays: int(age / hygieneDay), Total: total, Items: out})
}
