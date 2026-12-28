package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// patchWindowAttentionItems lists servers whose last update window ended without the update.
func (rt *Router) patchWindowAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 04bde240119a
	s, ok := any(rt.apps).(patchWindowStore)
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	windows, err := s.ListPatchWindows(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list patch windows failed", slog.String("error", err.Error()))
		return nil
	}
	var out []attention.Item
	for _, w := range windows {
		if !patchWindowMissed(w, now) {
			continue
		}
		name := w.NodeID
		if !rt.isLocalGuardNode(w.NodeID) {
			n, err := rt.nodes.GetNode(r.Context(), w.NodeID)
			if err != nil {
				// A window can outlive its server.
				continue
			}
			name = n.Name
		}
		it := feedItem(attention.Warning, attention.KindPatchBatch, name, w.LastDetail,
			map[string]string{"server": name, "reason": w.LastDetail, "status": w.LastStatus})
		it.Action = "Open the server and update it, or change its update window"
		it.Link = "/nodes/" + w.NodeID
		out = append(out, it)
	}
	return out
}

func patchWindowMissed(w store.PatchWindow, now time.Time) bool {
	switch w.LastStatus {
	case patchWindowFailed, patchWindowSkipped:
		return true
	case patchWindowWaiting:
		_, open := patchWindowKey(w, now)
		return !open
	}
	return false
}
