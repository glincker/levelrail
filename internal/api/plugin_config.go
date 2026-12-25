package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/plugin"
)

type setPluginConfigRequest struct {
	Config       json.RawMessage `json:"config"`
	ConfirmHosts []string        `json:"confirm_hosts,omitempty"`
	Revision     string          `json:"revision,omitempty"`
}

type pluginConfigHostsResponse struct {
	Error      string   `json:"error"`
	Code       string   `json:"code"`
	AddedHosts []string `json:"added_hosts"`
}

// refusePluginConfigAgent keeps plugin settings, which can open new outbound hosts, for people.
func (rt *Router) refusePluginConfigAgent(w http.ResponseWriter, r *http.Request) bool {
	// ref: 1579295b7c9f
	if agent, err := rt.callerAgentToken(r); err != nil || agent != nil || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agent tokens cannot read or change plugin settings, ask a person to do it")
		return true
	}
	return false
}

// handleGetPluginConfig returns a plugin's settings without secret values, and its schema.
func (rt *Router) handleGetPluginConfig(w http.ResponseWriter, r *http.Request) {
	if rt.refusePluginConfigAgent(w, r) {
		return
	}
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	view, err := m.ConfigOf(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writePluginError(w, "config", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleSetPluginConfig saves new settings and restarts the plugin, restoring the old ones if it fails.
func (rt *Router) handleSetPluginConfig(w http.ResponseWriter, r *http.Request) {
	if rt.refusePluginConfigAgent(w, r) {
		return
	}
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	var req setPluginConfigRequest
	if err := decodeJSONBodyLimit(r, &req, pluginBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be JSON")
		return
	}
	res, err := m.Reconfigure(r.Context(), r.PathValue("name"), plugin.ConfigUpdate{
		Config: req.Config, ConfirmHosts: req.ConfirmHosts, Revision: req.Revision,
	}, rt.pluginActor(r))
	var hosts *plugin.HostsNotConfirmedError
	var rejected *plugin.ConfigRejectedError
	switch {
	case errors.As(err, &hosts):
		writeJSON(w, http.StatusConflict, pluginConfigHostsResponse{Error: hosts.Error(), Code: "confirm_hosts", AddedHosts: hosts.Added})
	case errors.Is(err, plugin.ErrConfigStale):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &rejected):
		writeError(w, http.StatusUnprocessableEntity, rejected.Error())
	case err != nil:
		rt.writePluginError(w, "config", err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}
