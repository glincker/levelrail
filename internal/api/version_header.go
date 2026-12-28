package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"

	"github.com/glincker/levelrail/internal/version"
)

const (
	headerServerVersion = "X-Levelrail-Version"
	headerTokenExpires  = "X-Levelrail-Token-Expires" //nolint:gosec // header name, not a credential
)

// setServerVersionHeader runs only after the auth and ability gate has passed, so anonymous scanners and rejected callers never learn the build.
func setServerVersionHeader(w http.ResponseWriter) {
	if version.Version != "" {
		w.Header().Set(headerServerVersion, version.Version)
	}
}

// setTokenExpiryHeader tells a token's own caller it expires inside the widest reminder window shorter
// than its lifetime. Platform tokens and tokens shorter than every window are expected to lapse.
func (rt *Router) setTokenExpiryHeader(ctx context.Context, w http.ResponseWriter, rec *store.APIToken) {
	if rec.ExpiresAt == nil {
		return
	}
	windows := rt.reminderWindows(ctx)
	if len(windows) == 0 {
		return
	}
	// windows are widest first
	lifetime := rec.ExpiresAt.Sub(rec.CreatedAt)
	var window time.Duration
	for _, days := range windows {
		if d := time.Duration(days) * 24 * time.Hour; lifetime > d {
			window = d
			break
		}
	}
	if window == 0 || time.Until(*rec.ExpiresAt) > window {
		return
	}
	if rec.OwnerUserID == "" && rec.AgentName == "" {
		if s := rt.tokenScopeOf(ctx, rec.ID); s != nil && s.TeamID == systemTokenTeamID {
			return
		}
	}
	w.Header().Set(headerTokenExpires, rec.ExpiresAt.UTC().Format(time.RFC3339))
}
