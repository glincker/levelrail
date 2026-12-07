package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/store"
)

// cloudflareTunnelTokenReader is the optional secrets capability used to mask the exact stored token.
type cloudflareTunnelTokenReader interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

type cloudflareTunnelLogsResource struct {
	// Available is false when there is no connector container, such as while the tunnel is off.
	Available bool   `json:"available"`
	Logs      string `json:"logs"`
}

// handleCloudflareTunnelLogs handles GET /api/v1/settings/cloudflare-tunnel/logs.
func (rt *Router) handleCloudflareTunnelLogs(w http.ResponseWriter, r *http.Request) {
	// ref: 6e9b8e24fa58
	lines := 0
	if raw := r.URL.Query().Get("lines"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "lines must be a positive number")
			return
		}
		lines = n
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "container logs are not available on this control plane")
		return
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		rt.internalError(w, "api: cloudflare tunnel logs: runtime", err)
		return
	}

	var token string
	if reader, ok := rt.cloudflareTunnelSecrets.(cloudflareTunnelTokenReader); ok {
		// A missing token is normal; the shape based redaction still applies.
		token, err = reader.Resolve(r.Context(), store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey)
		if err != nil {
			rt.logger.Debug("api: cloudflare tunnel logs: no stored token to mask", slog.String("error", err.Error()))
		}
	}

	out, found, err := cloudflaretunnel.Logs(r.Context(), runtime, rt.brand.ShortName, lines, token)
	if errors.Is(err, cloudflaretunnel.ErrLogsUnsupported) {
		writeError(w, http.StatusNotImplemented, "container logs are not available on this control plane")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare tunnel logs", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareTunnelLogsResource{Available: found, Logs: out})
}
