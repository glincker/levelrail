package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/oncall"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	onCallCheckDefaultDays   = 28
	onCallCheckMaxDays       = 90
	onCallCheckDefaultStreak = 3
)

// onCallDirectory collects who and what a schedule can reach; no address, target or delivery error leaves it.
func (rt *Router) onCallDirectory(ctx context.Context) (oncall.Directory, error) {
	// ref: b52d9a30067c
	d := oncall.NewDirectory()
	users, err := rt.auth.ListUsers(ctx)
	if err != nil {
		return d, err
	}
	for _, u := range users {
		d.AddPerson(u.ID, u.Email, u.DisplayName)
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		return d, err
	}
	limit := onCallCheckDefaultStreak
	if rt.runtimeSettings != nil {
		limit = rt.runtimeSettings.Int(ctx, runtimesettings.KeyAlertsChannelFailStreak)
	}
	streaks, _ := rt.notificationDeliveries.(channelStreakReader)
	for _, c := range channels {
		state := oncall.ChannelState{Name: c.Name, Enabled: c.Enabled}
		if streaks != nil && c.Enabled {
			n, _, err := streaks.ChannelFailStreak(ctx, c.ID, limit)
			if err != nil {
				return d, err
			}
			state.Failing = n >= limit
		}
		d.Channels[c.ID] = state
	}
	return d, nil
}

func (rt *Router) onCallCheckDays(w http.ResponseWriter, r *http.Request) (int, bool) {
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > onCallCheckMaxDays {
			writeError(w, http.StatusBadRequest, "days must be 1 to "+strconv.Itoa(onCallCheckMaxDays))
			return 0, false
		}
		return n, true
	}
	if rt.runtimeSettings != nil {
		return rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyOnCallCheckDays), true
	}
	return onCallCheckDefaultDays, true
}

func (rt *Router) checkOnCall(w http.ResponseWriter, r *http.Request, list []store.OnCallSchedule) ([]oncall.Report, bool) {
	days, ok := rt.onCallCheckDays(w, r)
	if !ok {
		return nil, false
	}
	if rt.notificationChannels == nil {
		writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
		return nil, false
	}
	dir, err := rt.onCallDirectory(r.Context())
	if err != nil {
		rt.internalError(w, "api: on-call check", err)
		return nil, false
	}
	now := time.Now().UTC().Truncate(time.Second)
	out := []oncall.Report{}
	for _, sc := range list {
		report, err := oncall.Check(oncall.FromStore(sc), dir, now, now.AddDate(0, 0, days))
		if err != nil {
			rt.internalError(w, "api: on-call check", err)
			return nil, false
		}
		out = append(out, report)
	}
	return out, true
}

func (rt *Router) handleOnCallCheck(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	list, err := s.ListOnCallSchedules(r.Context())
	if err != nil {
		rt.internalError(w, "api: on-call check", err)
		return
	}
	enabled := list[:0]
	for _, sc := range list {
		if sc.Enabled {
			enabled = append(enabled, sc)
		}
	}
	if out, ok := rt.checkOnCall(w, r, enabled); ok {
		writeJSON(w, http.StatusOK, out)
	}
}

func (rt *Router) handleOnCallScheduleCheck(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.onCall(w)
	if !ok {
		return
	}
	got, err := s.GetOnCallSchedule(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrOnCallNotFound) {
		writeError(w, http.StatusNotFound, "unknown schedule")
		return
	}
	if err != nil {
		rt.internalError(w, "api: on-call schedule check", err)
		return
	}
	if out, ok := rt.checkOnCall(w, r, []store.OnCallSchedule{*got}); ok {
		writeJSON(w, http.StatusOK, out[0])
	}
}
