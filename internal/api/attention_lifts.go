package api

import (
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// homeServerAttentionItems is the LAN address and backup drive rows. Root: both show host details.
func (rt *Router) homeServerAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: af068f253fc3
	if !hasAbility(abilities, AbilityRoot) || rt.runtimeSettings == nil {
		return nil
	}
	return append(rt.lanAddressItems(r.Context()), rt.offlineDriveItems(r.Context(), now)...)
}
