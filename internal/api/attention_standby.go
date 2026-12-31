package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/cpbackup"
)

// standbyAttentionItems raises the control plane standby copy when it failed or went stale. Root only.
func (rt *Router) standbyAttentionItems(r *http.Request, abilities []string) []attention.Item {
	p, ok := rt.cpDR.(standbyProvider)
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	sb := p.StandbyCopy()
	if sb == nil {
		return nil
	}
	return standbyStatusItems(sb.Status(r.Context()))
}

func standbyStatusItems(st cpbackup.StandbyStatus) []attention.Item {
	var detail string
	switch st.State {
	case cpbackup.StandbyFailed:
		detail = "The standby copy is failing: " + safeNoticeError(st.Error)
	case cpbackup.StandbyStale:
		detail = "The standby copy is older than it should be."
	default:
		return nil
	}
	params := map[string]string{"state": st.State}
	if st.LastSyncAt != nil {
		params["since"] = st.LastSyncAt.UTC().Format(time.RFC3339)
		detail += " Last synced " + params["since"] + "."
	}
	it := feedItem(attention.Warning, attention.KindStandbyUnhealthy, "control-plane", detail, params)
	it.Title = "Control plane standby copy is not current"
	it.Action = "Open control plane backup and check the standby destination."
	it.Link = "/settings/control-plane-backup"
	it.Class = attention.ClassIncident
	return []attention.Item{it}
}
