package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// Rows scanned per app to find the last run that was not a skip.
const scheduleHistoryScan = 20

// scheduleFailure is one scheduled source whose last run failed.
type scheduleFailure struct {
	source string
	app    string
	title  string
	reason string
	at     time.Time
	tab    string
	// keepAfterDeploy: a deploy does not fix this schedule.
	keepAfterDeploy bool
}

type scheduleHistoryBatchReader interface {
	ListAppScheduleHistoryForServices(ctx context.Context, names []string, limit int) (map[string][]store.AppScheduleHistoryEntry, error)
}

var _ scheduleHistoryBatchReader = (*store.DB)(nil)

// scheduleHistories returns each app's recent runs; a failed read leaves that app out.
func (rt *Router) scheduleHistories(ctx context.Context, names []string) map[string][]store.AppScheduleHistoryEntry {
	// ref: b4870d874226
	if b, ok := rt.appSchedules.(scheduleHistoryBatchReader); ok {
		out, err := b.ListAppScheduleHistoryForServices(ctx, names, scheduleHistoryScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list schedule history failed", slog.String("error", err.Error()))
		}
		return out
	}
	out := make(map[string][]store.AppScheduleHistoryEntry, len(names))
	for _, name := range names {
		history, err := rt.appSchedules.ListAppScheduleHistory(ctx, name, scheduleHistoryScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list schedule history failed", slog.String("error", err.Error()), slog.String("name", name))
			continue
		}
		out[name] = history
	}
	return out
}

// scheduleFailingAttentionItems raises one item per failing schedule of a visible app.
func (rt *Router) scheduleFailingAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	failures := append(rt.failedDeploySchedules(ctx), rt.failedRebuildSchedules(ctx)...)
	failures = append(failures, rt.failedPowerSchedules(ctx)...)
	if len(failures) == 0 {
		return nil
	}
	visible := map[string]bool{}
	for _, name := range rt.attentionAppNames(r) {
		visible[name] = true
	}
	var items []attention.Item
	for _, f := range failures {
		if !visible[f.app] || (!f.keepAfterDeploy && !f.at.IsZero() && rt.deployedSince(ctx, f.app, f.at)) {
			continue
		}
		detail := secretmask.Mask(strings.TrimSpace(f.reason))
		if !f.at.IsZero() {
			detail = "Ran " + f.at.UTC().Format(time.RFC3339) + ". " + detail
		}
		it := feedItem(attention.Warning, attention.KindScheduleFailing, f.app, strings.TrimSpace(detail), map[string]string{
			"app": f.app, "source": f.source,
		})
		it.ID = attention.KindScheduleFailing + ":" + f.source + ":" + f.app
		it.Title = f.title
		it.Link = "/apps/" + url.PathEscape(f.app) + f.tab
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

func (rt *Router) failedDeploySchedules(ctx context.Context) []scheduleFailure {
	lister, ok := rt.appSchedules.(interface {
		ListEnabledAppSchedules(ctx context.Context) ([]store.AppSchedule, error)
	})
	if !ok {
		return nil
	}
	schedules, err := lister.ListEnabledAppSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list app schedules failed", slog.String("error", err.Error()))
		return nil
	}
	names := make([]string, len(schedules))
	for i, s := range schedules {
		names[i] = s.ServiceName
	}
	histories := rt.scheduleHistories(ctx, names)
	var out []scheduleFailure
	for _, s := range schedules {
		for _, h := range histories[s.ServiceName] {
			if h.Status != store.AppScheduleHistoryFired && h.Status != store.AppScheduleHistoryFailed {
				continue
			}
			if h.Status == store.AppScheduleHistoryFailed {
				out = append(out, scheduleFailure{
					source: "deploy", app: s.ServiceName, reason: h.Reason, at: h.FiredAt, tab: "/deploys",
					title: "Scheduled deploy of " + s.ServiceName + " failed",
				})
			}
			break
		}
	}
	return out
}

func (rt *Router) failedRebuildSchedules(ctx context.Context) []scheduleFailure {
	lister, ok := rt.apps.(interface {
		ListAppRebuildSchedules(ctx context.Context) ([]store.AppRebuildSchedule, error)
	})
	if !ok {
		return nil
	}
	schedules, err := lister.ListAppRebuildSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list rebuild schedules failed", slog.String("error", err.Error()))
		return nil
	}
	var out []scheduleFailure
	for _, s := range schedules {
		reason, failed := strings.CutPrefix(s.LastResult, "failed: ")
		if !failed {
			continue
		}
		out = append(out, scheduleFailure{
			source: "rebuild", app: s.AppName, reason: reason, at: s.LastFired, tab: "/deploys",
			title: "Scheduled rebuild of " + s.AppName + " failed",
		})
	}
	return out
}

// failedPowerSchedules covers scheduled restart, stop and start; the failure count resets on success.
func (rt *Router) failedPowerSchedules(ctx context.Context) []scheduleFailure {
	st, ok := rt.apps.(appRestartScheduleStore)
	if !ok {
		return nil
	}
	// A far future cutoff and no limit list every row.
	rows, err := st.ListDueAppRestartSchedules(ctx, "9999", -1)
	if err != nil {
		rt.logger.Warn("api: attention feed: list restart schedules failed", slog.String("error", err.Error()))
		return nil
	}
	var out []scheduleFailure
	for _, s := range rows {
		if s.Failures == 0 {
			continue
		}
		action := normalizeAction(s.Action)
		at, _ := time.Parse(time.RFC3339, s.LastRunAt)
		out = append(out, scheduleFailure{
			source: action, app: s.AppName, at: at, keepAfterDeploy: true,
			reason: fmt.Sprintf("%s. %d failed runs in a row.", s.LastReason, s.Failures),
			title:  "Scheduled " + action + " of " + s.AppName + " is failing",
		})
	}
	return out
}
