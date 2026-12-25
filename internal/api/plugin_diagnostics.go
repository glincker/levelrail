package api

import (
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/plugin"
)

// handlePluginDiagnostics returns the last kept output, failure count and next retry of one plugin.
func (rt *Router) handlePluginDiagnostics(w http.ResponseWriter, r *http.Request) {
	// ref: 956a0a230d63
	// A plugin can print its own credential, so the output never reaches an agent.
	if !rt.mayReadPluginDetail(r) {
		writeError(w, http.StatusForbidden, "agent tokens cannot read plugin output, ask a person to check")
		return
	}
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	d, err := m.Diagnostics(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writePluginError(w, "diagnostics", err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, d)
}

// handlePluginKeyUses lists the installed plugins that stop if a trusted key is removed.
func (rt *Router) handlePluginKeyUses(w http.ResponseWriter, r *http.Request) {
	if !rt.mayReadPluginDetail(r) {
		writeError(w, http.StatusForbidden, "agent tokens cannot list what a plugin key signs, ask a person to check")
		return
	}
	m, ok := rt.pluginManager(w)
	if !ok {
		return
	}
	uses, err := m.KeyUses(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.writePluginKeyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, uses)
}

func (rt *Router) writePluginKeyError(w http.ResponseWriter, err error) {
	if errors.Is(err, plugin.ErrNotFound) {
		writeError(w, http.StatusNotFound, "trusted key not found")
		return
	}
	rt.writePluginError(w, "key uses", err)
}

// confirmPluginKeyUses refuses a removal whose shown list is no longer the current one.
func (rt *Router) confirmPluginKeyUses(w http.ResponseWriter, r *http.Request, m *plugin.Manager) bool {
	confirm := r.URL.Query().Get("confirm_uses")
	if confirm == "" {
		return true
	}
	uses, err := m.KeyUses(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.writePluginKeyError(w, err)
		return false
	}
	if confirm != uses.Fingerprint {
		writeError(w, http.StatusConflict, "the plugins signed by this key changed since they were shown, check the list again")
		return false
	}
	return true
}
