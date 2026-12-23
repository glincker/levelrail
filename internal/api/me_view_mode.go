package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	preferenceViewModeKey        = "view_mode"
	preferenceEventViewMode      = "preferences.view_mode.updated"
	preferenceEventViewModeReset = "preferences.view_mode.reset"
)

var (
	viewModeSurfaces = []string{"project", "infra", "shell"}
	viewModeValues   = []string{"dashboard", "canvas"}
	// The whole-site shell offers Classic or Canvas, a separate value set from the page surfaces.
	shellModeValues = []string{"classic", "canvas"}
)

// meViewModeResource holds one mode per surface; an unset surface is omitted.
type meViewModeResource struct {
	Project string `json:"project,omitempty"`
	Infra   string `json:"infra,omitempty"`
	Shell   string `json:"shell,omitempty"`
}

func validViewMode(m string) bool {
	// ref: c5a4e4a41c52
	return containsString(viewModeValues, m)
}

func validShellMode(m string) bool {
	return containsString(shellModeValues, m)
}

// readViewModes drops stored values an older build wrote that are no longer known.
func readViewModes(raw string) meViewModeResource {
	var out meViewModeResource
	_ = json.Unmarshal([]byte(raw), &out)
	if !validViewMode(out.Project) {
		out.Project = ""
	}
	if !validViewMode(out.Infra) {
		out.Infra = ""
	}
	if !validShellMode(out.Shell) {
		out.Shell = ""
	}
	return out
}

// handleGetMeViewMode returns the caller's own saved view mode per surface.
func (rt *Router) handleGetMeViewMode(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := rt.accountCaller(w, r, AbilityRead)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	v, found, err := db.GetUserPreference(r.Context(), userID, preferenceViewModeKey)
	if err != nil {
		rt.internalError(w, "api: get view mode preference failed", err)
		return
	}
	out := meViewModeResource{}
	if found {
		out = readViewModes(v)
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutMeViewMode saves {"surface":"project|infra|shell","mode":"dashboard|canvas"} (shell takes classic|canvas), keeping the other surface.
func (rt *Router) handlePutMeViewMode(w http.ResponseWriter, r *http.Request) {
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
		Surface string `json:"surface"`
		Mode    string `json:"mode"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !containsString(viewModeSurfaces, req.Surface) {
		writeError(w, http.StatusBadRequest, "surface must be one of "+strings.Join(viewModeSurfaces, ", "))
		return
	}
	values, valid := viewModeValues, validViewMode
	if req.Surface == "shell" {
		values, valid = shellModeValues, validShellMode
	}
	if !valid(req.Mode) {
		writeError(w, http.StatusBadRequest, "mode must be one of "+strings.Join(values, ", "))
		return
	}
	cur := meViewModeResource{}
	if v, found, err := db.GetUserPreference(r.Context(), userID, preferenceViewModeKey); err == nil && found {
		cur = readViewModes(v)
	}
	switch req.Surface {
	case "project":
		cur.Project = req.Mode
	case "infra":
		cur.Infra = req.Mode
	default:
		cur.Shell = req.Mode
	}
	b, err := json.Marshal(cur)
	if err != nil {
		rt.internalError(w, "api: encode view mode preference failed", err)
		return
	}
	if err := db.SetUserPreference(r.Context(), userID, preferenceViewModeKey, string(b), preferenceDefaultMaxBytes); err != nil {
		rt.internalError(w, "api: save view mode preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventViewMode, http.StatusOK)
	writeJSON(w, http.StatusOK, cur)
}

// handleDeleteMeViewMode drops both saved modes so the dashboard applies.
func (rt *Router) handleDeleteMeViewMode(w http.ResponseWriter, r *http.Request) {
	userID, viaSession, ok := rt.accountCaller(w, r, AbilityWrite)
	if !ok {
		return
	}
	db := rt.userPreferencesDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "preferences are not available on this server")
		return
	}
	if err := db.DeleteUserPreference(r.Context(), userID, preferenceViewModeKey); err != nil {
		rt.internalError(w, "api: reset view mode preference failed", err)
		return
	}
	rt.recordAccountAction(r, userID, viaSession, preferenceEventViewModeReset, http.StatusOK)
	writeJSON(w, http.StatusOK, meViewModeResource{})
}
