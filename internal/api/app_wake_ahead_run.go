package api

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/wakeahead"
)

// wakeAheadInterval must stay under the shortest lead time.
const wakeAheadInterval = 30 * time.Second

// wakeAheadScheduleLookback covers a monthly sleep schedule.
const wakeAheadScheduleLookback = 35 * 24 * time.Hour

type wakeAheadStore interface {
	ServicesWithActiveDeploy(ctx context.Context) (map[string]bool, error)
	AddWakeAheadWake(ctx context.Context, w store.WakeAheadWake) error
	SettleWakeAheadWake(ctx context.Context, id int64, result string, usedAt time.Time) error
	ListWakeAheadWakes(ctx context.Context, name string) ([]store.WakeAheadWake, error)
	ListWakeAheadWakesByResult(ctx context.Context, result string) ([]store.WakeAheadWake, error)
	ListWakeAheadOutcomes(ctx context.Context) ([]store.WakeAheadOutcome, error)
}

func (rt *Router) wakeAheadStore() wakeAheadStore {
	// ref: c53f4a2910c0
	s, _ := rt.appSleep.(wakeAheadStore)
	return s
}

// wakeAheadConfig is the env tuning with the live settings over it.
func (rt *Router) wakeAheadConfig(ctx context.Context) wakeahead.Config {
	c := wakeahead.ConfigFromEnv(os.Getenv)
	s := rt.runtimeSettings
	if s == nil {
		return c
	}
	c.Enabled = s.Bool(ctx, runtimesettings.KeyWakeAheadEnabled)
	if d := s.Duration(ctx, runtimesettings.KeyWakeAheadLead); d > 0 {
		c.Lead = d
	}
	if f, err := strconv.ParseFloat(s.String(ctx, runtimesettings.KeyWakeAheadMinShare), 64); err == nil && f > 0.5 && f <= 1 {
		c.MinShare = f
	}
	return c
}

// wakeAheadHistory joins the recorded wakes with the uses of early woken apps,
// which leave no wake event. events are newest first.
func wakeAheadHistory(events []store.SleepEvent, wakes []store.WakeAheadWake) wakeahead.History {
	h := wakeahead.History{Visits: wakeahead.VisitsFromEvents(events)}
	if len(events) > 0 {
		h.From = events[len(events)-1].At
	}
	for _, w := range wakes {
		// A use after the app slept again already has its own wake event.
		if w.Result == wakeahead.ResultHit {
			h.Visits = append(h.Visits, w.UsedAt)
		}
	}
	return h
}

// RunWakeAhead wakes sleeping apps shortly before their expected use until ctx
// is done. It does nothing while the setting is off.
func (rt *Router) RunWakeAhead(ctx context.Context) {
	ticker := time.NewTicker(wakeAheadInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rt.wakeAheadTick(ctx, time.Now())
		}
	}
}

func (rt *Router) wakeAheadTick(ctx context.Context, now time.Time) {
	ws, events := rt.wakeAheadStore(), rt.sleepEvents()
	if ws == nil || events == nil {
		return
	}
	// Settled even when off, so a wake made before that still gets its result.
	rt.settleEarlyWakes(ctx, ws, events, now)
	cfg := rt.wakeAheadConfig(ctx)
	if !cfg.Enabled {
		return
	}
	settings, err := rt.appSleep.ListAppSleep(ctx)
	if err != nil {
		rt.logger.Warn("api: wake ahead: list apps", slog.String("error", err.Error()))
		return
	}
	deploying, err := ws.ServicesWithActiveDeploy(ctx)
	if err != nil {
		rt.logger.Warn("api: wake ahead: list active deploys", slog.String("error", err.Error()))
		return
	}
	schedules, err := rt.wakeAheadSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: wake ahead: list sleep schedules", slog.String("error", err.Error()))
		return
	}
	for _, a := range settings {
		if a.Sleeping && !deploying[a.ServiceName] {
			rt.wakeAheadApp(ctx, ws, events, a, schedules, cfg, now)
		}
	}
}

// wakeAheadSchedules returns the sleep schedules that currently run.
func (rt *Router) wakeAheadSchedules(ctx context.Context) ([]store.SleepSchedule, error) {
	st, ok := rt.databases.(sleepScheduleStore)
	if !ok || (rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeySleepSchedulesEnabled)) {
		return nil, nil
	}
	list, err := st.ListSleepSchedules(ctx)
	return slices.DeleteFunc(list, func(s store.SleepSchedule) bool { return !s.Enabled }), err
}

// scheduledToSleep reports whether a schedule put name to sleep after since and
// has not woken it again. An app already asleep records no event for that.
func scheduledToSleep(schedules []store.SleepSchedule, name string, since, now time.Time) bool {
	if floor := now.Add(-wakeAheadScheduleLookback); since.Before(floor) {
		since = floor
	}
	return slices.ContainsFunc(schedules, func(s store.SleepSchedule) bool {
		if !slices.Contains(s.Apps, name) {
			return false
		}
		loc, err := time.LoadLocation(s.Timezone)
		if err != nil {
			return false
		}
		after := since
		if created, err := time.Parse(time.RFC3339, s.Created); err == nil && created.After(after) {
			after = created
		}
		return dueSleepAction(s, loc, after, now) == sleepActionSleep
	})
}

// wakeAheadApp wakes one sleeping app when an expected visit is close.
func (rt *Router) wakeAheadApp(ctx context.Context, ws wakeAheadStore, es sleepEventStore, a store.AppSleep, schedules []store.SleepSchedule, cfg wakeahead.Config, now time.Time) {
	name := a.ServiceName
	warn := func(msg string, err error) {
		rt.logger.Warn("api: wake ahead: "+msg, slog.String("app", name), slog.String("error", err.Error()))
	}
	events, err := es.ListSleepEvents(ctx, name, time.Time{}, wakeAheadEventLimit)
	if err != nil {
		warn("list history", err)
		return
	}
	// Only an idle sleep is undone: a person or a schedule meant the others.
	last := slices.IndexFunc(events, func(e store.SleepEvent) bool {
		return e.Kind == store.SleepEventSlept || e.Kind == store.SleepEventWoke
	})
	if last < 0 || events[last].Kind != store.SleepEventSlept || events[last].Reason != store.SleepReasonIdleTimeout {
		return
	}
	if scheduledToSleep(schedules, name, events[last].At, now) {
		return
	}
	wakes, err := ws.ListWakeAheadWakes(ctx, name)
	if err != nil {
		warn("list early wakes", err)
		return
	}
	plans := wakeahead.Upcoming(wakeAheadHistory(events, wakes), now, cfg)
	i := slices.IndexFunc(plans, func(p wakeahead.Plan) bool { return p.Due(now) })
	if i < 0 {
		return
	}
	plan := plans[i]
	outcomes := make([]wakeahead.Outcome, 0, len(wakes))
	for _, w := range wakes {
		// One early wake per expected visit, however soon the app sleeps again.
		if plan.Start.Before(w.WindowEnd) && w.WindowStart.Before(plan.End) {
			return
		}
		outcomes = append(outcomes, wakeahead.Outcome{Plan: wakeahead.Plan{End: w.WindowEnd}, Result: w.Result})
	}
	if wakeahead.Paused(outcomes, now, cfg) || rt.retainedWakeBlocked(ctx, name) || rt.spendCapped(ctx, name) {
		return
	}
	if code, _, err := rt.wakeHold(ctx, name); err != nil || code != "" {
		if err != nil {
			warn("check hold", err)
		}
		return
	}
	woke, err := appsleep.Wake(ctx, rt.appSleep, rt.apps, rt.reconcileNudger, name, now)
	record := store.WakeAheadWake{ServiceName: name, WindowStart: plan.Start, WindowEnd: plan.End, WokeAt: now, Result: wakeahead.ResultPending}
	switch {
	case err != nil:
		// Counted as a miss, so a failing wake backs off too.
		warn("wake", err)
		record.Result = wakeahead.ResultUnused
		rt.recordSleepEvent(ctx, store.SleepEvent{ServiceName: name, Kind: store.SleepEventWakeFailed, At: now, Reason: store.SleepReasonPredicted, Detail: err.Error(), Actor: "system"})
	case !woke:
		return
	default:
		record.SleepEventID = rt.recordSleepEvent(ctx, appsleep.WokeEvent(name, store.SleepReasonPredicted, "system", a.Since, now))
		rt.watchWake(name, record.SleepEventID, now, store.SleepReasonPredicted)
		rt.syncPortWake(ctx)
	}
	if err := ws.AddWakeAheadWake(ctx, record); err != nil {
		warn("record early wake", err)
	}
}

// settleEarlyWakes decides whether each pending early wake was used.
func (rt *Router) settleEarlyWakes(ctx context.Context, ws wakeAheadStore, es sleepEventStore, now time.Time) {
	pending, err := ws.ListWakeAheadWakesByResult(ctx, wakeahead.ResultPending)
	if err != nil {
		rt.logger.Warn("api: wake ahead: list pending", slog.String("error", err.Error()))
		return
	}
	for _, w := range pending {
		events, err := es.ListSleepEvents(ctx, w.ServiceName, w.WokeAt, wakeAheadEventLimit)
		if err != nil {
			rt.logger.Warn("api: wake ahead: list history", slog.String("app", w.ServiceName), slog.String("error", err.Error()))
			continue
		}
		var readyAt time.Time
		sleptAgain := false
		for _, e := range events {
			if e.ID == w.SleepEventID && e.WakeLatencyMs != nil {
				readyAt = e.At.Add(time.Duration(*e.WakeLatencyMs) * time.Millisecond)
			}
			sleptAgain = sleptAgain || e.Kind == store.SleepEventSlept
		}
		visits := wakeahead.VisitsFromEvents(events)
		if rt.sleepActivity != nil {
			if snap, ok := rt.sleepActivity.Snapshot(w.ServiceName); ok && snap.LastRequest.After(w.WokeAt) {
				visits = append(visits, snap.LastRequest)
			}
		}
		visits = slices.DeleteFunc(visits, func(t time.Time) bool { return t.Before(w.WokeAt) })
		plan := wakeahead.Plan{WakeAt: w.WokeAt, Start: w.WindowStart, End: w.WindowEnd}
		o := wakeahead.Measure(plan, readyAt, visits, now)
		if o.Result == wakeahead.ResultPending {
			continue
		}
		// A visitor who found it asleep again waited after all.
		if o.Result == wakeahead.ResultHit && sleptAgain && slices.ContainsFunc(events, func(e store.SleepEvent) bool {
			return e.Kind == store.SleepEventWoke && e.At.Equal(o.VisitAt)
		}) {
			o.Result = wakeahead.ResultEarly
		}
		if err := ws.SettleWakeAheadWake(ctx, w.ID, o.Result, o.VisitAt); err != nil {
			rt.logger.Warn("api: wake ahead: settle", slog.String("app", w.ServiceName), slog.String("error", err.Error()))
		}
	}
}
