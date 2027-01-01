package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/ddns"
)

type ddnsStatusReader interface {
	Status() ddns.StatusView
}

// ddnsAttentionItems raises one item while the dynamic DNS alert is active.
func (rt *Router) ddnsAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 33783a52c56c
	// A nil *ddns.Manager would pass the interface nil check.
	if rt.ddnsMgr == nil {
		return nil
	}
	return rt.ddnsStatusItems(r, abilities, rt.ddnsMgr)
}

func (rt *Router) ddnsStatusItems(r *http.Request, abilities []string, mgr ddnsStatusReader) []attention.Item {
	if !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	st := mgr.Status()
	if !st.AlertActive {
		return nil
	}
	return []attention.Item{feedItem(attention.Warning, attention.KindDDNSFailing, "dynamic-dns",
		"The last update failed: "+safeNoticeError(st.LastError), nil)}
}
