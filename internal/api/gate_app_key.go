package api

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/appkeys"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tokenhash"
)

const (
	appKeyIDHeader   = "X-Levelrail-Key-Id"
	appKeyNameHeader = "X-Levelrail-Key-Name"
)

// appKeyRefused is one answer for a missing, wrong, expired or revoked key.
func appKeyRefused(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, "invalid or missing API key")
}

// appKeyCheck answers the ingress for a domain that requires an API key. Every failure refuses.
func (rt *Router) appKeyCheck(w http.ResponseWriter, r *http.Request, req gateRequest) {
	if !req.https {
		writeError(w, http.StatusForbidden, "API keys are only accepted over HTTPS")
		return
	}
	if rt.appKeys == nil {
		writeError(w, http.StatusServiceUnavailable, "API keys are not available")
		return
	}
	ctx := r.Context()
	gate, found, err := rt.appKeys.GetDomainKeyGate(ctx, req.host)
	if err != nil {
		rt.internalError(w, "api: app key check: load gate failed", err, slog.String("domain", req.host))
		return
	}
	if !found || !gate.Enabled {
		appKeyRefused(w)
		return
	}
	presented := r.Header.Get(gate.HeaderName)
	if presented == "" {
		appKeyRefused(w)
		return
	}
	now := time.Now()
	if err := rt.appKeyMeter.Load(ctx, rt.appKeys, now); err != nil {
		rt.internalError(w, "api: app key check: load usage failed", err)
		return
	}
	k, err := rt.appKeys.FindDomainAPIKey(ctx, req.host, tokenhash.Sum(presented))
	if errors.Is(err, store.ErrDomainAPIKeyNotFound) {
		appKeyRefused(w)
		return
	}
	if err != nil {
		rt.internalError(w, "api: app key check: lookup failed", err, slog.String("domain", req.host))
		return
	}
	if !appkeys.Usable(*k, now) {
		appKeyRefused(w)
		return
	}
	if retry, ok := rt.appKeyMeter.Admit(*k, now); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retry.Seconds())))))
		writeError(w, http.StatusTooManyRequests, "API key limit reached")
		return
	}
	w.Header().Set(appKeyIDHeader, k.ID)
	w.Header().Set(appKeyNameHeader, k.Name)
	w.WriteHeader(http.StatusOK)
}
