package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type execEnabledLister interface {
	ListExecEnabledServiceNames(ctx context.Context) ([]string, error)
}

// execEnabledApps answers for every failing app from one read when the store can.
func (rt *Router) execEnabledApps(ctx context.Context) func(string) bool {
	if lister, ok := rt.apps.(execEnabledLister); ok {
		names, err := lister.ListExecEnabledServiceNames(ctx)
		if err == nil {
			set := make(map[string]bool, len(names))
			for _, n := range names {
				set[n] = true
			}
			return func(name string) bool { return set[name] }
		}
		rt.logger.Warn("api: attention feed: list exec enabled apps failed", slog.String("error", err.Error()))
	}
	return func(name string) bool {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		return err == nil && svc.ExecEnabled
	}
}

// scheduledTaskAttentionItems raises one item per enabled task of a visible app
// that failed enough runs in a row. It never carries the command or its output.
func (rt *Router) scheduledTaskAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: f376664f9549
	if rt.scheduledTasks == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	apps, err := listAppHeads(ctx, rt.apps, store.AppListFilter{})
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	var names []string
	for _, svc := range apps {
		if !store.IsCanaryService(svc.Name) && canSee(svc.Name) {
			names = append(names, svc.Name)
		}
	}
	byApp, err := rt.tasksForServices(ctx, names)
	if err != nil {
		rt.logger.Warn("api: attention feed: list scheduled tasks failed", slog.String("error", err.Error()))
		return nil
	}
	threshold := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyScheduledTasksAttentionFailures)
	var execEnabled func(string) bool
	var items []attention.Item
	for _, name := range names {
		var exec string
		for _, t := range byApp[name] {
			if !t.Enabled || t.ConsecutiveFailures < threshold || strings.HasPrefix(t.Name, oneShotTaskNamePrefix) {
				continue
			}
			if exec == "" {
				exec = "off"
				if execEnabled == nil {
					execEnabled = rt.execEnabledApps(ctx)
				}
				if execEnabled(name) {
					exec = "on"
				}
			}
			label := t.Name
			if label == "" {
				label = t.ID
			}
			detail := fmt.Sprintf("task %s failed %d runs in a row", label, t.ConsecutiveFailures)
			params := map[string]string{
				"app": name, "task_id": t.ID, "name": label,
				"failures": strconv.Itoa(t.ConsecutiveFailures), "exec": exec,
				// Running a task needs root, the same as the run route.
				"can_run": strconv.FormatBool(exec == "on" && hasAbility(abilities, AbilityRoot)),
			}
			rt.addJobHealthReason(ctx, t, &detail, params)
			it := feedItem(attention.Warning, attention.KindScheduledTaskFailing, name, detail, params)
			it.ID = attention.KindScheduledTaskFailing + ":" + t.ID
			it.Link = "/apps/" + name + "/scheduled-tasks"
			items = append(items, it)
		}
	}
	return items
}
