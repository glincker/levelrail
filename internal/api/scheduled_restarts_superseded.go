package api

import (
	"context"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// maxMissedWalk bounds the walk over occurrences missed during downtime.
const maxMissedWalk = 20000

// supersededReason says when a later opposite office hours time has already passed, so a
// stop and a start both missed during downtime leave the app as the newest one says.
func supersededReason(ctx context.Context, st appRestartScheduleStore, s store.AppRestartSchedule, now time.Time) (string, error) {
	// ref: af823e9c8f16
	var other string
	switch normalizeAction(s.Action) {
	case store.AppScheduleActionStop:
		other = store.AppScheduleActionStart
	case store.AppScheduleActionStart:
		other = store.AppScheduleActionStop
	default:
		return "", nil
	}
	o, err := st.GetAppRestartSchedule(ctx, s.AppName, other)
	if err != nil || o == nil || o.Incarnation != s.Incarnation {
		return "", err
	}
	mine, ok := cronAfter(s.Schedule, s.Timezone)
	theirs, theirsOK := cronAfter(o.Schedule, o.Timezone)
	latest, perr := time.Parse(time.RFC3339, s.NextRunAt)
	if !ok || !theirsOK || perr != nil {
		return "", nil
	}
	for range maxMissedWalk {
		t := mine(latest)
		if t.IsZero() || t.After(now) {
			break
		}
		latest = t
	}
	// Times before the other schedule was saved never happened.
	if set, serr := time.Parse(time.RFC3339, o.SetAt); serr == nil && set.After(latest) {
		latest = set
	}
	if t := theirs(latest); !t.IsZero() && !t.After(now) {
		return "a later " + other + " time has already passed", nil
	}
	return "", nil
}

// cronAfter returns the next-time function of a cron schedule; "@every" has no wall clock times.
func cronAfter(expr, zone string) (func(time.Time) time.Time, bool) {
	sched, err := cronexpr.Parse(strings.TrimSpace(expr))
	if err != nil {
		return nil, false
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return func(after time.Time) time.Time { return cronexpr.NextInLocation(sched, after, loc) }, true
}
