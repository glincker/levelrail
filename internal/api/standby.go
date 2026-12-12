package api

import (
	"encoding/json"
	"net/http"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type standbyProvider interface{ StandbyCopy() *cpbackup.Standby }

func (rt *Router) standbyOrNotImplemented(w http.ResponseWriter) (*cpbackup.Standby, bool) {
	// ref: 8292e74a8dbe
	if p, ok := rt.cpDR.(standbyProvider); ok && p.StandbyCopy() != nil && rt.runtimeSettings != nil {
		return p.StandbyCopy(), true
	}
	writeError(w, http.StatusNotImplemented, "the control plane standby copy is not available on this instance")
	return nil, false
}

func (rt *Router) handleGetControlPlaneStandby(w http.ResponseWriter, r *http.Request) {
	sb, ok := rt.standbyOrNotImplemented(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, sb.Status(r.Context()))
}

type controlPlaneStandbyRequest struct {
	TargetID   *string `json:"target_id,omitempty"`
	Interval   *string `json:"interval,omitempty"`
	StaleAfter *string `json:"stale_after,omitempty"`
}

// refuseStandbyTargetChange keeps non-root callers from altering or removing the target holding the standby copy.
func (rt *Router) refuseStandbyTargetChange(w http.ResponseWriter, r *http.Request, id string) bool {
	if rt.runtimeSettings == nil || rt.runtimeSettings.CPStandby(r.Context()).TargetID != id || rt.callerHasAbility(r, AbilityRoot) {
		return false
	}
	writeError(w, http.StatusForbidden, "this target holds the control plane standby copy; changing or removing it requires root")
	return true
}

// refuseStandbyTargetValue applies the dedicated endpoint's target checks to the generic settings write.
func (rt *Router) refuseStandbyTargetValue(w http.ResponseWriter, r *http.Request, raw json.RawMessage) bool {
	var id string
	if json.Unmarshal(raw, &id) != nil || id == "" {
		return false
	}
	if rt.rejectHiddenTargets(w, r, id) {
		return true
	}
	if p, ok := rt.cpDR.(standbyProvider); ok && p.StandbyCopy() != nil {
		if err := p.StandbyCopy().Check(r.Context(), id); err != nil {
			rt.writeCPDRError(w, "standby", err)
			return true
		}
	}
	return false
}

// handleSetControlPlaneStandby writes the runtime settings behind the standby copy.
// The target goes last, so a rejected duration never leaves the copy half configured.
func (rt *Router) handleSetControlPlaneStandby(w http.ResponseWriter, r *http.Request) {
	sb, ok := rt.standbyOrNotImplemented(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[controlPlaneStandbyRequest](w, r, 1<<16)
	if !ok {
		return
	}
	if id := req.TargetID; id != nil && *id != "" {
		if rt.rejectHiddenTargets(w, r, *id) {
			return
		}
		if err := sb.Check(r.Context(), *id); err != nil {
			rt.writeCPDRError(w, "standby", err)
			return
		}
	}
	for _, change := range []struct {
		key   string
		value *string
	}{
		{runtimesettings.KeyCPStandbyInterval, req.Interval},
		{runtimesettings.KeyCPStandbyStaleAfter, req.StaleAfter},
		{runtimesettings.KeyCPStandbyTarget, req.TargetID},
	} {
		if change.value == nil {
			continue
		}
		if err := rt.setStandbySetting(r, change.key, *change.value); err != nil {
			rt.writeSettingError(w, "api: set standby copy", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, sb.Status(r.Context()))
}

func (rt *Router) setStandbySetting(r *http.Request, key, value string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	before, err := rt.runtimeSettings.Get(r.Context(), key)
	if err != nil {
		return err
	}
	after, err := rt.runtimeSettings.Set(r.Context(), key, raw, rt.eventActor(r))
	if err != nil {
		return err
	}
	rt.recordSettingChange(r, before, after)
	return nil
}
