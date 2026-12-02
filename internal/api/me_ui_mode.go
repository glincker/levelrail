package api

import (
	"net/http"
)

const (
	preferenceUIModeKey    = "ui_mode"
	preferenceEventUIMode  = "preferences.ui_mode.updated"
	preferenceEventUIReset = "preferences.ui_mode.reset"
)

// validUIModes mirrors UI_MODES in web/src/lib/uiMode.ts; keep the two lists in step.
var validUIModes = map[string]bool{
	"laptop": true, "homelab": true, "vps-single": true,
	"vps-multi": true, "team-k8s": true, "iac": true,
}

type meUIModeResource struct {
	Mode *string `json:"mode"`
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
	if found && validUIModes[v] {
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
	if !validUIModes[req.Mode] {
		writeError(w, http.StatusBadRequest, "mode must be one of laptop, homelab, vps-single, vps-multi, team-k8s or iac")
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
