package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/nas/truenas"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/tlspin"
)

const (
	truenasSecretsService = "_cp/truenas" //nolint:gosec // a namespace, not a credential
	truenasBodyLimit      = 1 << 14
)

type truenasStatusResource struct {
	Connected   bool   `json:"connected"`
	Host        string `json:"host,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

func (rt *Router) registerTrueNASRoutes(mux *http.ServeMux) {
	// ref: 12245a1adfff
	// Reports the TrueNAS connection, never the API key.
	mux.HandleFunc("GET /api/v1/nas/truenas", rt.requireAbility(AbilityRoot, rt.handleGetTrueNAS))
	// Signs in with the key, then stores the connection encrypted.
	mux.HandleFunc("PUT /api/v1/nas/truenas", rt.requireAbility(AbilityRoot, rt.handlePutTrueNAS))
	// Forgets the connection and its key.
	mux.HandleFunc("DELETE /api/v1/nas/truenas", rt.requireAbility(AbilityRoot, rt.handleDeleteTrueNAS))
	// Lists pools, datasets, disks and active alerts. Read only.
	mux.HandleFunc("GET /api/v1/nas/truenas/overview", rt.requireAbility(AbilityRoot, rt.handleTrueNASOverview))
	// Creates a new dataset and shares it; confirm must equal the dataset.
	mux.HandleFunc("POST /api/v1/nas/truenas/shares", rt.requireAbility(AbilityRoot, rt.handleTrueNASShare))
}

// withTrueNAS signs in, runs fn and closes the session.
func (rt *Router) withTrueNAS(ctx context.Context, cfg truenas.Config, fn func(context.Context, *truenas.Session) error) error {
	ctx, cancel := context.WithTimeout(ctx, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrueNASTimeout))
	defer cancel()
	s, err := truenas.Dial(ctx, cfg)
	if err != nil {
		return err
	}
	defer s.Close()
	if fn == nil {
		return nil
	}
	return fn(ctx, s)
}

func (rt *Router) truenasError(w http.ResponseWriter, msg string, err error) {
	var cert *tlspin.UntrustedError
	var apiErr *truenas.APIError
	switch {
	case errors.Is(err, errNotConnected):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, truenas.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &cert):
		writeJSON(w, http.StatusConflict, map[string]string{"error": cert.Error(), "fingerprint": cert.Fingerprint})
	case errors.Is(err, truenas.ErrUnauthorized):
		writeError(w, http.StatusBadGateway, err.Error())
	case errors.As(err, &apiErr):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		rt.logger.Warn(msg, slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not reach truenas, see the control plane log")
	}
}

func (rt *Router) handleGetTrueNAS(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadConnection[truenas.Config](r.Context(), rt, truenasSecretsService)
	if errors.Is(err, errNotConnected) {
		writeJSON(w, http.StatusOK, truenasStatusResource{})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get truenas failed", err)
		return
	}
	writeJSON(w, http.StatusOK, truenasStatusResource{Connected: true, Host: cfg.Host, Fingerprint: cfg.Fingerprint})
}

func (rt *Router) handlePutTrueNAS(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	cfg, ok := decodeJSON[truenas.Config](w, r, truenasBodyLimit)
	if !ok {
		return
	}
	if err := cfg.Validate(); err != nil {
		rt.truenasError(w, "api: truenas config", err)
		return
	}
	if err := rt.withTrueNAS(r.Context(), cfg, nil); err != nil {
		rt.truenasError(w, "api: truenas connect test failed", err)
		return
	}
	if err := rt.saveConnection(r.Context(), truenasSecretsService, cfg); err != nil {
		rt.internalError(w, "api: save truenas connection failed", err)
		return
	}
	writeJSON(w, http.StatusOK, truenasStatusResource{Connected: true, Host: cfg.Host, Fingerprint: cfg.Fingerprint})
}

func (rt *Router) handleDeleteTrueNAS(w http.ResponseWriter, r *http.Request) {
	rt.forgetConnection(w, r, truenasSecretsService)
}

func (rt *Router) handleTrueNASOverview(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadConnection[truenas.Config](r.Context(), rt, truenasSecretsService)
	var out truenas.Overview
	if err == nil {
		err = rt.withTrueNAS(r.Context(), cfg, func(ctx context.Context, s *truenas.Session) error {
			var err error
			out, err = s.Overview(ctx)
			return err
		})
	}
	if err != nil {
		rt.truenasError(w, "api: truenas overview failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleTrueNASShare(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[struct {
		Dataset  string `json:"dataset"`
		Protocol string `json:"protocol"`
		Confirm  string `json:"confirm"`
	}](w, r, truenasBodyLimit)
	if !ok {
		return
	}
	if err := truenas.CheckShare(req.Dataset, req.Protocol); err != nil {
		rt.truenasError(w, "api: truenas share", err)
		return
	}
	if req.Confirm != req.Dataset {
		writeError(w, http.StatusBadRequest, "confirm must equal the dataset")
		return
	}
	cfg, err := loadConnection[truenas.Config](r.Context(), rt, truenasSecretsService)
	var out truenas.Share
	if err == nil {
		err = rt.withTrueNAS(r.Context(), cfg, func(ctx context.Context, s *truenas.Session) error {
			var err error
			out, err = s.CreateShare(ctx, req.Dataset, req.Protocol)
			return err
		})
	}
	if err != nil {
		rt.truenasError(w, "api: truenas create share failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}
