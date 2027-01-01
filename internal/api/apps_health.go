package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// appHealthResource is GET/PUT /api/v1/apps/{name}/health's body.
type appHealthResource struct {
	Name   string               `json:"name"`
	Health *store.ServiceHealth `json:"health"`
	// Revision identifies Health; send it back as If-Match to write only over what was read.
	Revision string `json:"revision"`
}

const healthChangedMessage = "health config changed since you read it, read again and retry"

// healthUpdater is the compare-and-swap write; the real store has it.
type healthUpdater interface {
	UpdateServiceHealthIf(ctx context.Context, name string, expected, next *store.ServiceHealth) (bool, error)
}

func healthView(name string, h *store.ServiceHealth) appHealthResource {
	raw, _ := json.Marshal(h)
	sum := sha256.Sum256(raw)
	return appHealthResource{Name: name, Health: h, Revision: hex.EncodeToString(sum[:])[:16]}
}

func validateHealth(h *store.ServiceHealth) error {
	if h == nil {
		return nil
	}
	for _, p := range []struct {
		name  string
		probe *store.ServiceProbe
	}{{"readiness", h.Readiness}, {"liveness", h.Liveness}, {"startup", h.Startup}} {
		if p.probe == nil {
			continue
		}
		if err := p.probe.ProbeConfig().Validate(); err != nil {
			return fmt.Errorf("health.%s: %w", p.name, err)
		}
		if err := spec.ValidateProbePort(p.probe.Port, len(p.probe.Exec) > 0); err != nil {
			return fmt.Errorf("health.%s: %w", p.name, err)
		}
	}
	return nil
}

func (rt *Router) handleGetAppHealth(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get app health: load app failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, healthView(name, svc.Health))
}

// handleSetAppHealth replaces only an app's health config; an optional If-Match
// with the revision from GET refuses with 409 when the config changed since.
// A body with neither probe (or a null health) clears it.
func (rt *Router) handleSetAppHealth(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req store.ServiceHealth
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := validateHealth(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	health := &req
	if req.Readiness == nil && req.Liveness == nil && req.Startup == nil && req.ReadyTimeout == 0 {
		health = nil
	}
	rt.saveAppHealth(w, r, name, health)
}

func (rt *Router) handleClearAppHealth(w http.ResponseWriter, r *http.Request) {
	rt.saveAppHealth(w, r, r.PathValue("name"), nil)
}

func (rt *Router) saveAppHealth(w http.ResponseWriter, r *http.Request, name string, health *store.ServiceHealth) {
	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if err == nil {
		health = keepSelfHeal(health, existing.Health)
		health = store.KeepComposeHealth(health, existing.Health)
		if rt.refuseBindMountRun(w, r, existing.BindMounts, probesChooseRun(health, existing.Health)) {
			return
		}
		if match := strings.Trim(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("If-Match")), "W/"), `"`); match != "" {
			upd, canSwap := rt.apps.(healthUpdater)
			if !canSwap {
				writeError(w, http.StatusNotImplemented, "conditional health updates are not available on this store")
				return
			}
			swapped := false
			if match == healthView(name, existing.Health).Revision {
				swapped, err = upd.UpdateServiceHealthIf(r.Context(), name, existing.Health, health)
			}
			if err == nil && !swapped {
				writeCodedError(w, http.StatusConflict, "health_changed", healthChangedMessage)
				return
			}
		} else {
			err = rt.apps.UpdateServiceHealth(r.Context(), name, health)
		}
	}
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set app health failed", err, slog.String("name", name))
		return
	}
	// A changed probe on an app stuck failing its old one must retry now, not at the breaker's pace.
	rt.nudgeController(application.ControllerName(name))
	writeJSON(w, http.StatusOK, healthView(name, health))
}
