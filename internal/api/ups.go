package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/ups"
)

const (
	upsSecretsService = "ups-settings"
	upsPasswordKey    = "password"
)

// UPSController is the running UPS monitor.
type UPSController interface {
	Status() ups.Status
	RestoreNow(ctx context.Context) error
}

// SetUPS attaches the UPS monitor; without one the UPS routes report disabled.
func (rt *Router) SetUPS(c UPSController) { rt.ups = c }

// SetWorkloadSuspended is a manual stop or start of one app or database.
func (rt *Router) SetWorkloadSuspended(ctx context.Context, ref startorder.Ref, suspended bool) error {
	// ref: 88922dd7fe55
	var err error
	if ref.Kind == startorder.KindDatabase {
		err = rt.setDatabaseSuspended(ctx, ref.Name, suspended)
	} else {
		err = rt.apps.UpdateServiceSuspended(ctx, ref.Name, suspended)
	}
	if err == nil {
		rt.nudgeReconciler()
	}
	return err
}

// UPSPower feeds the ups_on_battery alert. known is false while the UPS cannot be read.
func (rt *Router) UPSPower() (onBattery, known bool, detail string) {
	if rt.ups == nil {
		return false, true, ""
	}
	st := rt.ups.Status()
	switch {
	case st.Phase == ups.PhaseDisabled:
		return false, true, ""
	case st.Reading == nil:
		return false, false, ""
	case !st.Reading.OnBattery:
		return false, true, ""
	}
	detail = "the server is running on battery"
	if c := st.Reading.ChargePercent; c != nil {
		detail += fmt.Sprintf(", charge %d%%", *c)
	}
	return true, true, detail
}

// UPSPassword returns the stored NUT password, empty when none is set.
func (rt *Router) UPSPassword(ctx context.Context) (string, error) {
	if rt.secrets == nil {
		return "", nil
	}
	ok, err := rt.secrets.Exists(ctx, upsSecretsService, upsPasswordKey)
	if err != nil || !ok {
		return "", err
	}
	return rt.secrets.Resolve(ctx, upsSecretsService, upsPasswordKey)
}

type upsStatusResource struct {
	Phase          string     `json:"phase"`
	Status         string     `json:"status,omitempty"`
	ChargePercent  *int       `json:"charge_percent,omitempty"`
	RuntimeSeconds *int64     `json:"runtime_seconds,omitempty"`
	Model          string     `json:"model,omitempty"`
	Error          string     `json:"error,omitempty"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
	Stopped        []string   `json:"stopped"`
	HasPassword    bool       `json:"has_password"`
}

type upsPasswordRequest struct {
	Password string `json:"password"`
}

// handleGetUPS reports the last UPS reading and what is held stopped.
//
// GET /api/v1/system/ups
func (rt *Router) handleGetUPS(w http.ResponseWriter, r *http.Request) {
	res := upsStatusResource{Phase: string(ups.PhaseDisabled), Stopped: []string{}}
	if rt.ups != nil {
		st := rt.ups.Status()
		if st.Phase != "" {
			res.Phase = string(st.Phase)
		}
		res.Error = st.Error
		if !st.ReadAt.IsZero() {
			res.ReadAt = &st.ReadAt
		}
		if st.Stopped != nil {
			res.Stopped = st.Stopped
		}
		if rd := st.Reading; rd != nil {
			res.Status, res.ChargePercent, res.Model = rd.Status, rd.ChargePercent, rd.Model
			if rd.Runtime != nil {
				secs := int64(rd.Runtime.Seconds())
				res.RuntimeSeconds = &secs
			}
		}
	}
	if rt.secrets != nil {
		ok, err := rt.secrets.Exists(r.Context(), upsSecretsService, upsPasswordKey)
		if err != nil {
			rt.internalError(w, "api: get ups: secrets check failed", err)
			return
		}
		res.HasPassword = ok
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSetUPSPassword stores the NUT password encrypted; it is never returned.
//
// PUT /api/v1/system/ups/password
func (rt *Router) handleSetUPSPassword(w http.ResponseWriter, r *http.Request) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}
	var req upsPasswordRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if err := rt.secrets.SetValueGuarded(r.Context(), upsSecretsService, upsPasswordKey, req.Password, false); err != nil {
		rt.internalError(w, "api: set ups password failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRestoreUPS starts everything an ordered stop is still holding, in order.
//
// POST /api/v1/system/ups/restore
func (rt *Router) handleRestoreUPS(w http.ResponseWriter, r *http.Request) {
	if rt.ups == nil {
		writeError(w, http.StatusNotImplemented, "ups monitoring is not running")
		return
	}
	if err := rt.ups.RestoreNow(r.Context()); err != nil {
		rt.internalError(w, "api: ups restore failed", err, slog.String("action", "restore"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
