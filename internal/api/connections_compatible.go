package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/connhub"
)

// consumerBackupTarget is the only consumer the compatibility lookup serves.
const consumerBackupTarget = "backup_target"

// handleCompatibleConnections lists saved connections whose keys can be reused
// to set up a backup target. No secret or secret reference is returned.
func (rt *Router) handleCompatibleConnections(w http.ResponseWriter, r *http.Request) {
	// ref: 927c89d80a4b
	q := r.URL.Query()
	if q.Get("consumer") == consumerRegistry {
		rt.writeRegistryGitSources(w, r, q.Get("provider"))
		return
	}
	if q.Get("consumer") != consumerBackupTarget {
		writeError(w, http.StatusBadRequest, "consumer must be backup_target or registry")
		return
	}
	provider := q.Get("provider")
	if provider == "" {
		writeError(w, http.StatusBadRequest, "provider is required")
		return
	}
	conns, err := rt.connectionHub().List(r.Context(), connhub.Filter{})
	if err != nil {
		rt.internalError(w, "api: compatible connections: list failed", err)
		return
	}
	viewer := rt.newConnectionViewer(r)
	var accessErr error
	granted := func(c connhub.Connection) bool {
		ok, err := viewer.readable(c)
		if err != nil {
			accessErr = err
			return false
		}
		return ok
	}
	// Backup targets are instance wide, so only instance connections cover them.
	out := connhub.ReusableFor(connhub.Consumer{Storage: provider}, conns, connhub.Target{Type: consumerBackupTarget}, granted)
	if accessErr != nil {
		rt.internalError(w, "api: compatible connections: access check failed", accessErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
