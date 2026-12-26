package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

// patchBatchAttentionItems reports the last multi server update if it failed or was stopped. A newer batch replaces it.
func (rt *Router) patchBatchAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 4beef90985c3
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	b, ok := rt.lastPatchBatch(r)
	if !ok {
		return nil
	}
	want := patchRunFailed
	switch b.Status {
	case patchRunFailed:
	case patchBatchStopped:
		want = patchBatchSkipped
	default:
		return nil
	}
	left := 0
	var server *patchBatchServer
	for i := range b.Servers {
		if b.Servers[i].Status == patchBatchSkipped {
			left++
		}
		if server == nil && b.Servers[i].Status == want {
			server = &b.Servers[i]
		}
	}
	if server == nil {
		return nil
	}
	reason := server.Error
	title := fmt.Sprintf("Update of server %s failed", server.Name)
	if b.Status == patchBatchStopped {
		reason = fmt.Sprintf("stopped before %d server(s) were updated", left)
		title = fmt.Sprintf("Server update stopped before %s", server.Name)
	}
	it := feedItem(attention.Warning, attention.KindPatchBatch, server.Name, reason,
		map[string]string{"server": server.Name, "reason": reason, "status": b.Status})
	it.Title = title
	it.Action = "Open Servers and update the remaining servers"
	it.Link = "/nodes"
	return []attention.Item{it}
}

// lastPatchBatch is the in memory batch, or the recorded one after a restart.
func (rt *Router) lastPatchBatch(r *http.Request) (patchBatch, bool) {
	s := patchBatchStateFor(rt.buildPatcher())
	s.mu.Lock()
	if s.current != nil {
		b := s.current.clone()
		s.mu.Unlock()
		return b, true
	}
	s.mu.Unlock()
	st, ok := rt.nodes.(patchBatchStore)
	if !ok {
		return patchBatch{}, false
	}
	raw, found, err := st.GetFixitSetting(r.Context(), patchBatchKey)
	if err != nil {
		rt.logger.Warn("api: attention feed: patch batch read failed", slog.String("error", err.Error()))
		return patchBatch{}, false
	}
	var b patchBatch
	if !found || json.Unmarshal([]byte(raw), &b) != nil {
		return patchBatch{}, false
	}
	return b, true
}
