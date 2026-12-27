package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindAssetWarranty = "asset_warranty"

	warrantyEnded  = "ended"
	warrantyEnding = "ending"
)

// warrantyStatus treats until as the last covered day. Empty means nothing to say.
func warrantyStatus(until string, now time.Time, lead time.Duration) string {
	// ref: 48854113ed27
	end, err := time.Parse(time.DateOnly, until)
	if err != nil {
		return ""
	}
	end = end.AddDate(0, 0, 1)
	switch {
	case !end.After(now):
		return warrantyEnded
	case end.Sub(now) <= lead:
		return warrantyEnding
	}
	return ""
}

func (rt *Router) assetWarrantyAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	records, ok := rt.nodes.(assetRecordStore)
	// Asset records are root only.
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	assets, err := rt.assetRecords(r.Context(), records)
	if err != nil {
		rt.logger.Warn("api: attention feed: list asset records failed", slog.String("error", err.Error()))
		return nil
	}
	lead := rt.runtimeSettings.AssetWarrantyLead(r.Context())
	var items []attention.Item
	for _, a := range assets {
		status := warrantyStatus(a.WarrantyUntil, now, lead)
		if status == "" {
			continue
		}
		verb := "ends"
		if status == warrantyEnded {
			verb = "ended"
		}
		it := feedItem(attention.Warning, kindAssetWarranty, a.Name, "Warranty "+verb+" on "+a.WarrantyUntil+".",
			map[string]string{"asset": a.ID, "asset_kind": a.Kind, "date": a.WarrantyUntil})
		it.Title = "Warranty of " + a.Name + " " + verb + " on " + a.WarrantyUntil
		it.Action = "Open the asset record and renew the warranty or plan a replacement"
		it.Link = "/homelab"
		if a.Kind == store.AssetServer {
			it.Link = "/nodes/" + a.ID
		}
		it.Class = attention.ClassRecommendation
		items = append(items, it)
	}
	return items
}
