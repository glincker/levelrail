package api

import (
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	preferenceUIModeKey    = "ui_mode"
	preferenceEventUIMode  = "preferences.ui_mode.updated"
	preferenceEventUIReset = "preferences.ui_mode.reset"
)

type meUIModeResource struct {
	Mode *string `json:"mode"`
}

// effectiveUIMode is the caller's own mode when they have one, else the instance setting.
func (rt *Router) effectiveUIMode(r *http.Request) string {
	userID, ok := rt.currentSessionUserID(r)
	if rec, found := r.Context().Value(tokenIdentityKey{}).(*store.APIToken); !ok && found {
		userID = rec.OwnerUserID
	}
	if db := rt.userPreferencesDB(); db != nil && userID != "" {
		if v, found, err := db.GetUserPreference(r.Context(), userID, preferenceUIModeKey); err == nil && found && runtimesettings.ValidUsageMode(v) {
			return v
		}
	}
	if rt.runtimeSettings == nil {
		return ""
	}
	return rt.runtimeSettings.String(r.Context(), runtimesettings.KeyUIMode)
}

// handleGetMeUIMode handles GET /api/v1/me/preferences/ui-mode: the caller's own mode override, or null.
func (rt *Router) handleGetMeUIMode(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, preferenceUIModeKey)
	if err != nil {
		rt.internalError(w, "api: get ui mode preference failed", err)
		return
	}
	out := meUIModeResource{}
	// A stored value outside the known list (older build) reads as unset.
	if found && runtimesettings.ValidUsageMode(v) {
		out.Mode = &v
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutMeUIMode handles PUT /api/v1/me/preferences/ui-mode with {"mode":"<known mode>"}.
func (rt *Router) handlePutMeUIMode(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !runtimesettings.ValidUsageMode(req.Mode) {
		writeError(w, http.StatusBadRequest, "mode must be one of "+strings.Join(runtimesettings.UsageModes, ", "))
		return
	}
	if err := db.SetUserPreference(r.Context(), userID, preferenceUIModeKey, req.Mode, preferenceDefaultMaxBytes); err != nil {
		rt.internalError(w, "api: save ui mode preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventUIMode, http.StatusOK)
	writeJSON(w, http.StatusOK, meUIModeResource{Mode: &req.Mode})
}

// handleDeleteMeUIMode handles DELETE /api/v1/me/preferences/ui-mode: removes the caller's override.
func (rt *Router) handleDeleteMeUIMode(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	if err := db.DeleteUserPreference(r.Context(), userID, preferenceUIModeKey); err != nil {
		rt.internalError(w, "api: reset ui mode preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventUIReset, http.StatusOK)
	writeJSON(w, http.StatusOK, meUIModeResource{})
}
