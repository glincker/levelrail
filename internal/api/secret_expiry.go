package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	secretExpiryDay          = 24 * time.Hour
	secretExpiryDefaultLimit = 200
	secretExpiryMaxLimit     = 1000
)

type secretExpiryStore interface {
	SetSecretExpiry(ctx context.Context, app, key string, expiresAt *time.Time) error
	ListExpiringSecrets(ctx context.Context, before time.Time, limit int) ([]store.ExpiringSecret, error)
	MarkSecretExpiryWarned(ctx context.Context, app, key string, days int) error
}

type setSecretExpiryRequest struct {
	// ExpiresAt is an RFC3339 time or a YYYY-MM-DD date (end of that day, UTC); empty clears it.
	ExpiresAt string `json:"expires_at"`
}

type expiringSecretResource struct {
	App       string `json:"app"`
	Key       string `json:"key"`
	ExpiresAt string `json:"expires_at"`
	DaysLeft  int    `json:"days_left"`
	Expired   bool   `json:"expired"`
}

type expiringSecretsResponse struct {
	WarnDays int                      `json:"warn_days"`
	Items    []expiringSecretResource `json:"items"`
}

func (rt *Router) secretExpiryWarnDays(ctx context.Context) int {
	// ref: fdf1f5b9ce37
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeySecretExpiryWarnDays)
}

// parseSecretExpiry accepts RFC3339 or a plain date; an empty value clears the expiry.
func parseSecretExpiry(raw string, now time.Time) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		d, derr := time.Parse(time.DateOnly, raw)
		if derr != nil {
			return nil, errors.New("expires_at must be an RFC3339 time or a YYYY-MM-DD date")
		}
		t = d.Add(secretExpiryDay - time.Second)
	}
	t = t.UTC().Truncate(time.Second)
	if !t.After(now) {
		return nil, errors.New("expires_at must be in the future")
	}
	return &t, nil
}

// handleSetSecretExpiry handles PUT /api/v1/apps/{name}/secrets/{key}/expiry.
func (rt *Router) handleSetSecretExpiry(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(secretExpiryStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	name, key := r.PathValue("name"), r.PathValue("key")
	if refuseReservedApp(w, name) {
		return
	}
	var req setSecretExpiryRequest
	if !decodeReq(w, r, &req) {
		return
	}
	at, err := parseSecretExpiry(req.ExpiresAt, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	err = st.SetSecretExpiry(r.Context(), name, key, at)
	if errors.Is(err, store.ErrSecretValueNotFound) {
		writeError(w, http.StatusNotFound, "no secret value set for this key yet")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set secret expiry failed", err, slog.String("name", name), slog.String("key", key))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListExpiringSecrets handles GET /api/v1/secrets/expiring?days=N: names and dates, never values.
func (rt *Router) handleListExpiringSecrets(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(secretExpiryStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	days := rt.secretExpiryWarnDays(r.Context())
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			writeError(w, http.StatusBadRequest, "days must be between 1 and 3650")
			return
		}
		days = n
	}
	now := time.Now().UTC()
	rows, err := st.ListExpiringSecrets(r.Context(), now.Add(time.Duration(days)*secretExpiryDay), secretExpiryDefaultLimit)
	if err != nil {
		rt.internalError(w, "api: list expiring secrets failed", err)
		return
	}
	out := make([]expiringSecretResource, len(rows))
	for i, s := range rows {
		out[i] = expiringSecretResource{
			App: s.App, Key: s.Key, ExpiresAt: s.ExpiresAt.UTC().Format(time.RFC3339),
			DaysLeft: int(s.ExpiresAt.Sub(now) / secretExpiryDay), Expired: !s.ExpiresAt.After(now),
		}
	}
	writeJSON(w, http.StatusOK, expiringSecretsResponse{WarnDays: days, Items: out})
}
