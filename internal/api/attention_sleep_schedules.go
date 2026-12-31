package api

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// sleepScheduleAttentionItems lists enabled schedules whose last run was refused or failed,
// for callers who may read every target of the schedule.
func (rt *Router) sleepScheduleAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 31c947f0eb75
	st, ok := rt.databases.(sleepScheduleStore)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	all, err := st.ListSleepSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list sleep schedules failed", slog.String("error", err.Error()))
		return nil
	}
	var failing []store.SleepSchedule
	for _, s := range all {
		if s.Enabled && sleepRunFailed(s.LastResult) {
			failing = append(failing, s)
		}
	}
	if len(failing) == 0 {
		return nil
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: sleep schedule caller failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range failing {
		ok, err := mayManageSchedule(ctx, actor, AbilityRead, s)
		if err != nil {
			rt.logger.Warn("api: attention feed: sleep schedule access failed", slog.String("schedule", s.Name), slog.String("error", err.Error()))
			continue
		}
		if !ok {
			continue
		}
		it := feedItem("warning", attention.KindSleepScheduleFailing, s.Name, safeNoticeError(s.LastResult),
			map[string]string{"schedule_id": s.ID})
		it.ID = attention.KindSleepScheduleFailing + ":" + s.ID
		if len(s.Apps) == 0 {
			it.Link = "/databases"
		}
		items = append(items, it)
	}
	return items
}

// sleepRunFailed reads the fixed start of a result, never the app names after it.
func sleepRunFailed(result string) bool {
	result = strings.TrimPrefix(result, sleepRunNowPrefix)
	for _, action := range []string{sleepActionSleep, sleepActionWake} {
		if strings.HasPrefix(result, action+" refused:") || strings.HasPrefix(result, action+" failed:") {
			return true
		}
	}
	return false
}
