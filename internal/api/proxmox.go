package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/proxmox"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/tlspin"
)

const (
	proxmoxSecretsService = "_cp/proxmox" //nolint:gosec // a namespace, not a credential
	proxmoxBodyLimit      = 1 << 14
)

type proxmoxStatusResource struct {
	Connected   bool   `json:"connected"`
	URL         string `json:"url,omitempty"`
	TokenID     string `json:"token_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (rt *Router) registerProxmoxRoutes(mux *http.ServeMux) {
	// ref: a68706b26b1d
	// Reports the Proxmox connection, never the token secret.
	mux.HandleFunc("GET /api/v1/proxmox", rt.requireAbility(AbilityRoot, rt.handleGetProxmox))
	// Tests the token against the server, then stores the connection encrypted.
	mux.HandleFunc("PUT /api/v1/proxmox", rt.requireAbility(AbilityRoot, rt.handlePutProxmox))
	// Forgets the connection and its token.
	mux.HandleFunc("DELETE /api/v1/proxmox", rt.requireAbility(AbilityRoot, rt.handleDeleteProxmox))
	// Reports the newest backup of every guest and recent failed backup tasks. Read only.
	mux.HandleFunc("GET /api/v1/proxmox/backups", rt.requireAbility(AbilityRoot, rt.handleProxmoxBackups))
	// Starts a snapshot backup of one guest; confirm must equal its VMID.
	mux.HandleFunc("POST /api/v1/proxmox/backups", rt.requireAbility(AbilityRoot, rt.handleProxmoxBackupNow))
	// Lists nodes, VMs, containers and storage, matched to servers. Read only.
	mux.HandleFunc("GET /api/v1/proxmox/inventory", rt.requireAbility(AbilityRoot, rt.handleProxmoxInventory))
}

func (rt *Router) proxmoxConfig(ctx context.Context) (proxmox.Config, error) {
	return loadConnection[proxmox.Config](ctx, rt, proxmoxSecretsService)
}

func (rt *Router) proxmoxClient(ctx context.Context, cfg proxmox.Config) *proxmox.Client {
	return proxmox.New(cfg, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyProxmoxTimeout))
}

func (rt *Router) proxmoxError(w http.ResponseWriter, msg string, err error) {
	var cert *tlspin.UntrustedError
	switch {
	case errors.Is(err, errNotConnected):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, proxmox.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &cert):
		writeJSON(w, http.StatusConflict, map[string]string{"error": cert.Error(), "fingerprint": cert.Fingerprint})
	case errors.Is(err, proxmox.ErrUnauthorized):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		rt.logger.Warn(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not reach proxmox, see the control plane log")
	}
}

func (rt *Router) handleGetProxmox(w http.ResponseWriter, r *http.Request) {
	cfg, err := rt.proxmoxConfig(r.Context())
	if errors.Is(err, errNotConnected) {
		writeJSON(w, http.StatusOK, proxmoxStatusResource{})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get proxmox failed", err)
		return
	}
	writeJSON(w, http.StatusOK, proxmoxStatusResource{Connected: true, URL: cfg.URL, TokenID: cfg.TokenID, Fingerprint: cfg.Fingerprint})
}

func (rt *Router) handlePutProxmox(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	cfg, ok := decodeJSON[proxmox.Config](w, r, proxmoxBodyLimit)
	if !ok {
		return
	}
	if err := cfg.Validate(); err != nil {
		rt.proxmoxError(w, "api: proxmox config", err)
		return
	}
	if _, err := rt.proxmoxClient(r.Context(), cfg).Resources(r.Context()); err != nil {
		rt.proxmoxError(w, "api: proxmox connect test failed", err)
		return
	}
	if err := rt.saveConnection(r.Context(), proxmoxSecretsService, cfg); err != nil {
		rt.internalError(w, "api: save proxmox connection failed", err)
		return
	}
	writeJSON(w, http.StatusOK, proxmoxStatusResource{Connected: true, URL: cfg.URL, TokenID: cfg.TokenID, Fingerprint: cfg.Fingerprint})
}

func (rt *Router) handleDeleteProxmox(w http.ResponseWriter, r *http.Request) {
	rt.forgetConnection(w, r, proxmoxSecretsService)
}

func (rt *Router) handleProxmoxInventory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, err := rt.proxmoxConfig(ctx)
	if err != nil {
		rt.proxmoxError(w, "api: proxmox inventory", err)
		return
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.internalError(w, "api: proxmox inventory: list servers failed", err)
		return
	}
	servers := make([]proxmox.Server, 0, len(nodes))
	for _, n := range nodes {
		servers = append(servers, proxmox.Server{ID: n.ID, Name: n.Name, Address: n.Address})
	}
	inv, err := rt.proxmoxClient(ctx, cfg).Inventory(ctx, servers, rt.runtimeSettings.Int(ctx, runtimesettings.KeyProxmoxGuestLookup))
	if err != nil {
		rt.proxmoxError(w, "api: proxmox inventory failed", err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}
