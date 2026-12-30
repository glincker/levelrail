package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// disabledTaskAttentionItems lists scheduled tasks of visible apps left turned off for a while.
func (rt *Router) disabledTaskAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: e9d51982c5f8
	if rt.scheduledTasks == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	names := rt.attentionAppNames(r)
	byApp, err := rt.tasksForServices(ctx, names)
	if err != nil {
		rt.logger.Warn("api: attention feed: list scheduled tasks failed", slog.String("error", err.Error()))
		return nil
	}
	days := rt.scheduleSetting(ctx, runtimesettings.KeyDisabledTaskDays, 14)
	before := now.Add(-time.Duration(days) * 24 * time.Hour)
	var items []attention.Item
	for _, app := range names {
		for _, t := range byApp[app] {
			if t.Enabled || strings.HasPrefix(t.Name, oneShotTaskNamePrefix) {
				continue
			}
			since, ran := t.CreatedAt, "false"
			if t.LastRunAt != nil {
				since, ran = *t.LastRunAt, "true"
			}
			if since.After(before) {
				continue
			}
			label := t.Name
			if label == "" {
				label = t.ID
			}
			at := since.UTC().Format(time.RFC3339)
			detail := "Task " + label + " is turned off and has not run since " + at + "."
			if t.LastRunAt == nil {
				detail = "Task " + label + " is turned off and has never run, it was created " + at + "."
			}
			it := feedItem(attention.Info, attention.KindTaskDisabled, app, detail, map[string]string{
				"app": app, "task_id": t.ID, "name": label, "since": at, "ran": ran,
				// Enabling a task needs root, the same as the enable route.
				"can_enable": strconv.FormatBool(hasAbility(abilities, AbilityRoot)),
			})
			it.ID = attention.KindTaskDisabled + ":" + t.ID
			it.Link = "/apps/" + url.PathEscape(app) + "/scheduled-tasks"
			items = append(items, it)
		}
	}
	return items
}
