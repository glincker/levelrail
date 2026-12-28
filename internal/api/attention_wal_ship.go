package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAttentionWALShipGrace     = "APP_ATTENTION_WAL_SHIP_GRACE" //nolint:gosec // env var name
	defaultAttentionWALShipGrace = 15 * time.Minute
)

// walShipAttentionItems raises one item per database whose log shipping has failed for longer than the grace.
func (rt *Router) walShipAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: eeac945b0157
	if rt.walShipStatus == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	grace := envDuration(envAttentionWALShipGrace, defaultAttentionWALShipGrace)
	var items []attention.Item
	for _, d := range dbs {
		shipping := d.PITREnabled || (d.Engine == store.EngineMongoDB && d.OplogTargetID != "")
		if !shipping || !canSee(d.Name) {
			continue
		}
		st, ok := rt.walShipStatus.WALShipStatus(d.Name)
		if !ok || st.LastError == "" || st.FailingSince.IsZero() || now.Sub(st.FailingSince) < grace {
			continue
		}
		detail := "Failing since " + st.FailingSince.UTC().Format(time.RFC3339) +
			", so recent changes are not in the backup target. Last error: " + safeNoticeError(st.LastError)
		it := feedItem(attention.Warning, attention.KindWALShipFailing, d.Name, detail, map[string]string{"database": d.Name})
		it.Title = "Log shipping of " + d.Name + " keeps failing"
		it.Action = "Run pitr status " + attention.ShellArg(d.Name) + ", then fix the backup target or the database. It clears after the next successful pass."
		it.Link = "/databases/" + url.PathEscape(d.Name)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
