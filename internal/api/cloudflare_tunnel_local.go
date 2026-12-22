package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareTunnelConnectorInUse = "connector_in_use"
	cloudflareTunnelRunHereReason  = "stores the connector token of a Cloudflare tunnel on this server and starts it"
)

var (
	errTunnelTokenShape = errors.New("cloudflare did not return a usable connector token")
	errTunnelTokenStore = errors.New("the connector token could not be stored")
)

type cloudflareLocalConnectorRequest struct {
	TunnelID string `json:"tunnel_id"`
	Replace  bool   `json:"replace"`
}

type cloudflareLocalConnector struct {
	TunnelID string `json:"tunnel_id"`
	Enabled  bool   `json:"enabled"`
}

// tunnelTokenReader is optional on CloudflareTunnelSecrets; without it any enabled connector needs replace.
type tunnelTokenReader interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

func tunnelTokenID(token string) string {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return ""
	}
	var t struct {
		Tunnel string `json:"t"`
	}
	if json.Unmarshal(raw, &t) != nil {
		return ""
	}
	return t.Tunnel
}

// runsOtherTunnel reports whether the built-in connector is on for a tunnel other than id.
func (rt *Router) runsOtherTunnel(ctx context.Context, id string) (bool, error) {
	settings, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(ctx)
	if err != nil || !settings.Enabled {
		return false, err
	}
	key := store.CloudflareTunnelSecretsKey()
	exists, err := rt.cloudflareTunnelSecrets.Exists(ctx, key, store.CloudflareTunnelTokenEnvKey)
	if err != nil || !exists {
		return false, err
	}
	reader, ok := rt.cloudflareTunnelSecrets.(tunnelTokenReader)
	if !ok {
		return true, nil
	}
	current, err := reader.Resolve(ctx, key, store.CloudflareTunnelTokenEnvKey)
	if err != nil {
		rt.logger.Warn("api: read cloudflare tunnel token failed", slog.String("error", err.Error()))
		return true, nil
	}
	return tunnelTokenID(current) != id, nil
}

// handleRunCloudflareTunnelHere starts a tunnel on the built-in connector. The token never leaves the server.
func (rt *Router) handleRunCloudflareTunnelHere(w http.ResponseWriter, r *http.Request) {
	if rt.cloudflareTunnelSecrets == nil {
		writeError(w, http.StatusNotImplemented, "cloudflare tunnel is not configured on this control plane (no master key set)")
		return
	}
	tc, ok := rt.cloudflareTunnelClient(w, r, false)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareLocalConnectorRequest](w, r, cloudflareTunnelBodyLimit)
	if !ok {
		return
	}
	if strings.TrimSpace(req.TunnelID) == "" {
		writeCloudflareTunnelError(w, http.StatusBadRequest, "invalid_request", "tunnel_id is required")
		return
	}
	tun, err := tc.Get(r.Context(), strings.TrimSpace(req.TunnelID))
	if err != nil {
		rt.cloudflareTunnelError(w, "api: get cloudflare tunnel", err)
		return
	}
	other, err := rt.runsOtherTunnel(r.Context(), tun.ID)
	if err != nil {
		rt.internalError(w, "api: check cloudflare tunnel connector failed", err)
		return
	}
	// Asked before step-up, so a one time code is not spent on a question.
	if other && !req.Replace {
		writeCloudflareTunnelError(w, http.StatusConflict, cloudflareTunnelConnectorInUse,
			"this server already runs another tunnel; replacing it stops the hostnames routed through that one")
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareTunnelRunHereReason) {
		return
	}
	err = rt.storeLocalConnector(r.Context(), tc.Token, tun.ID)
	rt.auditCloudflareTunnel(r, "cloudflare.tunnel.run_here", tun.ID, tun.Name, err)
	if err != nil {
		rt.cloudflareTunnelError(w, "api: run cloudflare tunnel here", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareLocalConnector{TunnelID: tun.ID, Enabled: true})
}

func (rt *Router) storeLocalConnector(ctx context.Context, fetch func(context.Context, string) (string, error), id string) error {
	token, err := fetch(ctx, id)
	if err != nil {
		return err
	}
	if !validTunnelToken(token) {
		return errTunnelTokenShape
	}
	if err := rt.cloudflareTunnelSecrets.SetValue(ctx, store.CloudflareTunnelSecretsKey(), store.CloudflareTunnelTokenEnvKey, token); err != nil {
		return errTunnelTokenStore
	}
	if err := rt.cloudflareTunnel.UpdateCloudflareTunnelSettings(ctx, store.CloudflareTunnelSettings{Enabled: true}); err != nil {
		return err
	}
	rt.tunnelConfigChanged(ctx, true)
	return nil
}
