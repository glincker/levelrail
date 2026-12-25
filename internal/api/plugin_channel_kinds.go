package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/plugin"
)

// pluginChannelKind carries no config, hosts or last error: any reader may see it.
type pluginChannelKind struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Running     bool   `json:"running"`
}

func toPluginChannelKinds(records []plugin.Record, running func(name string) bool) []pluginChannelKind {
	// ref: 757ef61e22f9
	out := []pluginChannelKind{}
	for _, rec := range records {
		if rec.Kind != plugin.KindNotificationChannel || rec.State == plugin.StateRemoving {
			continue
		}
		out = append(out, pluginChannelKind{
			Name: rec.Name, Description: rec.Description,
			Running: rec.State == plugin.StateEnabled && rec.ApprovedAt != "" && running(rec.Name),
		})
	}
	return out
}

// handleListPluginChannelKinds lists the installed notification plugins a channel can use.
func (rt *Router) handleListPluginChannelKinds(w http.ResponseWriter, r *http.Request) {
	if rt.plugins == nil {
		writeJSON(w, http.StatusOK, []pluginChannelKind{})
		return
	}
	records, err := rt.plugins.List(r.Context())
	if err != nil {
		rt.internalError(w, "api: list plugin channel kinds failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toPluginChannelKinds(records, rt.plugins.Running))
}
