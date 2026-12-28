package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/nas/unraid"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/tlspin"
)

const (
	unraidSecretsService = "_cp/unraid" //nolint:gosec // a namespace, not a credential
	unraidBodyLimit      = 1 << 14
)

type unraidStatusResource struct {
	Connected bool   `json:"connected"`
	URL       string `json:"url,omitempty"`
}

func (rt *Router) registerUnraidRoutes(mux *http.ServeMux) {
	// ref: 820deeb01336
	// Reports the Unraid connection, never the API key.
	mux.HandleFunc("GET /api/v1/nas/unraid", rt.requireAbility(AbilityRoot, rt.handleGetUnraid))
	// Reads the array with the key, then stores the connection encrypted.
	mux.HandleFunc("PUT /api/v1/nas/unraid", rt.requireAbility(AbilityRoot, rt.handlePutUnraid))
	// Forgets the connection and its key.
	mux.HandleFunc("DELETE /api/v1/nas/unraid", rt.requireAbility(AbilityRoot, rt.handleDeleteUnraid))
	// Lists array, disk, parity and share state with problems. Read only.
	mux.HandleFunc("GET /api/v1/nas/unraid/status", rt.requireAbility(AbilityRoot, rt.handleUnraidStatus))
}

func (rt *Router) unraidError(w http.ResponseWriter, msg string, err error) {
	var cert *tlspin.UntrustedError
	var apiErr *unraid.APIError
	switch {
	case errors.Is(err, errNotConnected):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, unraid.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &cert):
		writeJSON(w, http.StatusConflict, map[string]string{"error": cert.Error(), "fingerprint": cert.Fingerprint})
	case errors.Is(err, unraid.ErrUnauthorized), errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		rt.logger.Warn(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not reach unraid, see the control plane log")
	}
}

func (rt *Router) readUnraid(r *http.Request, cfg unraid.Config) (unraid.Status, error) {
	return unraid.Read(r.Context(), cfg, rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyUnraidTimeout))
}

func (rt *Router) handleGetUnraid(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadConnection[unraid.Config](r.Context(), rt, unraidSecretsService)
	if errors.Is(err, errNotConnected) {
		writeJSON(w, http.StatusOK, unraidStatusResource{})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get unraid failed", err)
		return
	}
	writeJSON(w, http.StatusOK, unraidStatusResource{Connected: true, URL: cfg.URL})
}

func (rt *Router) handlePutUnraid(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	cfg, ok := decodeJSON[unraid.Config](w, r, unraidBodyLimit)
	if !ok {
		return
	}
	err := cfg.Validate()
	if err == nil {
		_, err = rt.readUnraid(r, cfg)
	}
	if err != nil {
		rt.unraidError(w, "api: unraid connect failed", err)
		return
	}
	if err := rt.saveConnection(r.Context(), unraidSecretsService, cfg); err != nil {
		rt.internalError(w, "api: save unraid connection failed", err)
		return
	}
	writeJSON(w, http.StatusOK, unraidStatusResource{Connected: true, URL: cfg.URL})
}

func (rt *Router) handleDeleteUnraid(w http.ResponseWriter, r *http.Request) {
	rt.forgetConnection(w, r, unraidSecretsService)
}

func (rt *Router) handleUnraidStatus(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadConnection[unraid.Config](r.Context(), rt, unraidSecretsService)
	var out unraid.Status
	if err == nil {
		out, err = rt.readUnraid(r, cfg)
	}
	if err != nil {
		rt.unraidError(w, "api: unraid status failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
