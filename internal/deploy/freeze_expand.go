package deploy

import (
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// FreezeSpan is one concrete occurrence of a freeze.
type FreezeSpan struct{ Start, End time.Time }

// WindowSpans lists up to limit occurrences of a cron or vacation window overlapping [from, to).
func WindowSpans(w store.DeployFreezeWindow, from, to time.Time, limit int) ([]FreezeSpan, error) {
	// ref: e83ce92a7495
	if w.Scope == store.DeployFreezeScopeVacation {
		start, err := time.Parse(time.RFC3339, w.Cron)
		if err != nil {
			return nil, err
		}
		return overlapping(nil, start, start.Add(w.Duration), from, to), nil
	}
	sched, err := cronexpr.Parse(w.Cron)
	if err != nil {
		return nil, err
	}
	loc := time.UTC
	if w.Timezone != "" {
		if loc, err = time.LoadLocation(w.Timezone); err != nil {
			return nil, err
		}
	}
	// cronexpr works in UTC; walk the wall clock of loc held in UTC fields.
	wall := func(t time.Time) time.Time {
		l := t.In(loc)
		return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), 0, time.UTC)
	}
	instant := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
	}
	var out []FreezeSpan
	last := wall(to)
	for next := sched.Next(wall(from).Add(-w.Duration)); !next.IsZero() && next.Before(last) && len(out) < limit; next = sched.Next(next) {
		out = overlapping(out, instant(next), instant(next.Add(w.Duration)), from, to)
	}
	return out, nil
}

// NamedSpans lists up to limit occurrences of an enabled named freeze overlapping [from, to).
func NamedSpans(f store.DeployFreeze, from, to time.Time, limit int) ([]FreezeSpan, error) {
	if !f.Enabled {
		return nil, nil
	}
	if f.Kind == store.FreezeKindOnce {
		return overlapping(nil, f.StartsAt, f.EndsAt, from, to), nil
	}
	loc, err := time.LoadLocation(f.Timezone)
	if err != nil {
		return nil, err
	}
	at, err := time.Parse("15:04", f.StartTime)
	if err != nil {
		return nil, err
	}
	dur := time.Duration(f.DurationMinutes) * time.Minute
	var out []FreezeSpan
	for day := from.In(loc).AddDate(0, 0, -int(dur/(24*time.Hour))-1); day.Before(to) && len(out) < limit; day = day.AddDate(0, 0, 1) {
		if !slices.Contains(f.Weekdays, int(day.Weekday())) {
			continue
		}
		start := time.Date(day.Year(), day.Month(), day.Day(), at.Hour(), at.Minute(), 0, 0, loc)
		out = overlapping(out, start, start.Add(dur), from, to)
	}
	return out, nil
}

func overlapping(out []FreezeSpan, start, end, from, to time.Time) []FreezeSpan {
	if start.Before(to) && end.After(from) {
		out = append(out, FreezeSpan{Start: start, End: end})
	}
	return out
}
