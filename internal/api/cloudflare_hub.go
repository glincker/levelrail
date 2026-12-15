package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/hubs"
)

// CloudflareHubService is what the hub routes and the DNS fallback need.
type CloudflareHubService interface {
	Status(ctx context.Context) (cloudflarehub.Status, error)
	ConnectWith(ctx context.Context, token string, allowNarrower bool) (cloudflarehub.Status, error)
	Recheck(ctx context.Context) (cloudflarehub.Status, error)
	Roll(ctx context.Context) (cloudflarehub.Status, error)
	Disconnect(ctx context.Context) error
	TokenFor(ctx context.Context, feature string) (string, error)
}

type cloudflareHubConnectRequest struct {
	Token         string `json:"token"`
	AllowNarrower bool   `json:"allow_narrower"`
}

func (rt *Router) cloudflareHubOr501(w http.ResponseWriter) (CloudflareHubService, bool) {
	// ref: 6724cafb05ef
	if rt.cloudflareHub == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare is not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.cloudflareHub, true
}

func (rt *Router) cloudflareHubError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, hubs.ErrRestoreFailed):
		rt.logger.Error(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, hubs.ErrRestoreFailed.Error())
	case errors.Is(err, hubs.ErrTokenNarrower):
		writeTokenNarrower(w, err)
	case errors.Is(err, cloudflarehub.ErrGlobalKey), errors.Is(err, cloudflarehub.ErrEmptyToken), errors.Is(err, cloudflarehub.ErrInvalidToken):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, cloudflarehub.ErrCannotRoll):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, cloudflarehub.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "cloudflare could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

func (rt *Router) handleGetCloudflareHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.cloudflareHubError(w, "api: get cloudflare hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handlePutCloudflareHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareHubConnectRequest](w, r, 1<<14)
	if !ok {
		return
	}
	st, err := hub.ConnectWith(r.Context(), req.Token, req.AllowNarrower)
	// A rotation that stored the token is audited even when the reply below is an error.
	if st.Rotated {
		rt.auditHubRotate(r, "cloudflare", req.AllowNarrower, err)
	}
	if err != nil {
		rt.cloudflareHubError(w, "api: connect cloudflare hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleRecheckCloudflareHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Recheck(r.Context())
	if err != nil {
		rt.cloudflareHubError(w, "api: recheck cloudflare hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleRollCloudflareHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return
	}
	st, err := hub.Roll(r.Context())
	if st.Rotated {
		rt.auditHubRotate(r, "cloudflare", false, err)
	}
	if err != nil {
		rt.cloudflareHubError(w, "api: roll cloudflare hub", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (rt *Router) handleDeleteCloudflareHub(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return
	}
	if err := hub.Disconnect(r.Context()); err != nil {
		rt.internalError(w, "api: disconnect cloudflare hub", err)
		return
	}
	st, err := hub.Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: disconnect cloudflare hub: status", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// hubTokenFallback returns the hub token for a feature whose own credential is empty.
func (rt *Router) hubTokenFallback(ctx context.Context, feature string) string {
	if rt.cloudflareHub == nil {
		return ""
	}
	tok, err := rt.cloudflareHub.TokenFor(ctx, feature)
	if err != nil {
		rt.logger.Warn("api: cloudflare hub fallback failed")
		return ""
	}
	return tok
}
