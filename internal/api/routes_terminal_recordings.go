package api

import "net/http"

// registerTerminalRecordingRoutes adds the replay and delete routes. Replay needs app admin;
// the server-wide list and delete need server admin.
func (rt *Router) registerTerminalRecordingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/terminal-recordings", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleListAppTerminalRecordings))
	mux.HandleFunc("GET /api/v1/apps/{name}/terminal-recordings/{id}", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleGetTerminalRecording))
	mux.HandleFunc("GET /api/v1/terminal-recordings", rt.requireAbility(AbilityRoot, rt.handleListTerminalRecordings))
	mux.HandleFunc("DELETE /api/v1/terminal-recordings/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTerminalRecording))
}
