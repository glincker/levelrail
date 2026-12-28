package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// connectionSecretKey holds a whole connection (address and credential) as one secret,
// so a stored credential can never be sent to an address it was not given with.
const connectionSecretKey = "config"

var errNotConnected = errors.New("not connected, connect it first")

func loadConnection[T any](ctx context.Context, rt *Router, service string) (T, error) {
	// ref: 7272b7cd59ee
	var cfg T
	if rt.secrets == nil {
		return cfg, errNotConnected
	}
	ok, err := rt.secrets.Exists(ctx, service, connectionSecretKey)
	if err != nil {
		return cfg, fmt.Errorf("check %s: %w", service, err)
	}
	if !ok {
		return cfg, errNotConnected
	}
	raw, err := rt.secrets.Resolve(ctx, service, connectionSecretKey)
	if err != nil {
		return cfg, fmt.Errorf("read %s: %w", service, err)
	}
	// An empty value is a disconnected service.
	if raw == "" {
		return cfg, errNotConnected
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return cfg, fmt.Errorf("decode %s: %w", service, err)
	}
	return cfg, nil
}

func (rt *Router) saveConnection(ctx context.Context, service string, cfg any) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("encode %s: %w", service, err)
	}
	return rt.secrets.SetValueGuarded(ctx, service, connectionSecretKey, string(raw), false)
}

func (rt *Router) forgetConnection(w http.ResponseWriter, r *http.Request, service string) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	if err := rt.deleteConnectionSecret(r.Context(), service); err != nil {
		rt.internalError(w, "api: forget connection failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteConnectionSecret removes the stored credential; a store that cannot delete blanks it instead.
func (rt *Router) deleteConnectionSecret(ctx context.Context, service string) error {
	if del, ok := rt.secrets.(interface {
		DeleteValue(ctx context.Context, serviceName, envKey string) error
	}); ok {
		return del.DeleteValue(ctx, service, connectionSecretKey)
	}
	return rt.secrets.SetValueGuarded(ctx, service, connectionSecretKey, "", false)
}
