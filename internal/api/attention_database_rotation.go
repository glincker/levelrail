package api

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/dbrotate"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons of a database password rotation item.
const (
	rotationItemCopies    = "copies"
	rotationItemUnchecked = "unchecked"
	rotationItemProtected = "protected"
	rotationItemEmergency = "emergency"
	rotationItemFailed    = "failed"
	rotationItemStuck     = "stuck"
)

var rotationItemDetails = map[string]string{
	// Said to everyone who may read the database, so it names no app.
	rotationItemCopies:    "the scheduled rotation waits because a saved copy of this password is still in use",
	rotationItemUnchecked: "the scheduled rotation waits because the check before the rotation failed",
	rotationItemProtected: "the scheduled rotation waits because an app it would restart is protected or has changes waiting for approval",
	rotationItemEmergency: "the scheduled rotation waits because an emergency lock is on",
	rotationItemFailed:    "the last rotation failed and the old password is still in use",
	rotationItemStuck:     "a rotation started and it is not known yet which password the database holds",
}

func rotationItemReason(rec store.DatabasePasswordRotation) string {
	// ref: b1f55b0858e6
	switch {
	case rec.State == store.DBPasswordRotationPending && rec.LastError != "":
		return rotationItemStuck
	case rec.State == store.DBPasswordRotationFailed:
		return rotationItemFailed
	}
	switch dbrotate.Waiting(rec) {
	case dbrotate.ReasonCopies:
		return rotationItemCopies
	case dbrotate.ReasonCopyCheck:
		return rotationItemUnchecked
	case dbrotate.ReasonProtected:
		return rotationItemProtected
	case dbrotate.ReasonEmergency:
		return rotationItemEmergency
	}
	return ""
}

// databaseRotationAttentionItems lists owner password rotations that need a person.
func (rt *Router) databaseRotationAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.dbRotationStore == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	recs, err := rt.dbRotationStore.ListDatabasePasswordRotations(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list password rotations failed", slog.String("error", err.Error()))
		return nil
	}
	if len(recs) == 0 {
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, rec := range recs {
		reason := rotationItemReason(rec)
		if reason == "" || !canSee(rec.Database) {
			continue
		}
		it := feedItem(attention.Warning, attention.KindDBPasswordRotation, rec.Database, rotationItemDetails[reason], map[string]string{"reason": reason})
		it.Link = "/databases/" + url.PathEscape(rec.Database) + "/credentials"
		items = append(items, it)
	}
	return items
}
