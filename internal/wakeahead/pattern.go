package wakeahead

import (
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Repeat kinds of a pattern.
const (
	RepeatDaily  = "daily"
	RepeatWeekly = "weekly"
)

// History is what was recorded about one app.
type History struct {
	// From is when recording began; earlier periods are unknown, not empty.
	From time.Time
	// Visits are moments someone used an app that had been idle, including
	// visits to an app woken early, which leave no wake event.
	Visits []time.Time
}

// Plan is the next recorded visit time worth waking for.
type Plan struct {
	Repeat string
	// WakeAt is Start minus the lead; the visits recurred between Start and End.
	WakeAt, Start, End time.Time
	// Hits of Periods recorded days or weeks had a visit in this window.
	Hits, Periods int
}

// Due reports whether the early wake should happen now.
func (p Plan) Due(now time.Time) bool { return !now.Before(p.WakeAt) && now.Before(p.Start) }

// VisitsFromEvents returns the times of wakes caused by a person's request or
// connection. Health probes and bots are left out.
func VisitsFromEvents(events []store.SleepEvent) []time.Time {
	// ref: 090626e9bdbe
	var out []time.Time
	for _, e := range events {
		if e.Kind != store.SleepEventWoke || (e.Reason != store.SleepReasonRequest && e.Reason != store.SleepReasonPort) {
			continue
		}
		// The literals match appsleep.SourceHealthProbe and appsleep.SourceBot.
		if e.TriggerSource == "health probe" || e.TriggerSource == "bot" {
			continue
		}
		out = append(out, e.At)
	}
	return out
}

// Next returns the soonest window, not yet started, that recurred often enough
// in the recorded history. ok is false when off or the history is too thin.
func Next(h History, now time.Time, c Config) (Plan, bool) {
	if !c.Enabled || h.From.IsZero() || len(h.Visits) == 0 || c.Window <= 0 {
		return Plan{}, false
	}
	loc := c.Location
	if loc == nil {
		loc = time.UTC
	}
	visits := slices.Clone(h.Visits)
	slices.SortFunc(visits, time.Time.Compare)
	local := now.In(loc)
	var best Plan
	found := false
	consider := func(repeat string, step, lookback, need int) {
		// Yesterday is included so a window that spills past midnight is seen.
		for ahead := -1; ahead <= step; ahead++ {
			day := local.AddDate(0, 0, ahead)
			for _, p := range windows(visits, h.From, now, day, repeat, step, lookback, need, c) {
				if p.Start.After(now) && (!found || p.Start.Before(best.Start)) {
					best, found = p, true
				}
			}
		}
	}
	consider(RepeatDaily, 1, c.Days, c.MinDays)
	consider(RepeatWeekly, 7, c.Weeks, c.MinWeeks)
	return best, found
}

// windows returns the non overlapping qualifying windows on day, strongest first.
func windows(visits []time.Time, from, now, day time.Time, repeat string, step, lookback, need int, c Config) []Plan {
	need = max(need, minPeriodsNeeded)
	at := func(periodsBack, minute int) time.Time {
		d := day.AddDate(0, 0, -periodsBack*step)
		return time.Date(d.Year(), d.Month(), d.Day(), 0, minute, 0, 0, day.Location())
	}
	// Candidate starts are the minutes of day at which visits were recorded.
	minutes := map[int]bool{}
	for _, v := range visits {
		l := v.In(day.Location())
		minutes[l.Hour()*60+l.Minute()] = true
	}
	var found []Plan
	for minute := range minutes {
		p := Plan{Repeat: repeat, Start: at(0, minute)}
		p.End, p.WakeAt = p.Start.Add(c.Window), p.Start.Add(-c.Lead)
		for back := 1; back <= lookback; back++ {
			lo := at(back, minute)
			hi := lo.Add(c.Window)
			// Only periods fully recorded and already over count.
			if lo.Before(from) || !hi.Before(now) {
				continue
			}
			p.Periods++
			if _, ok := firstIn(visits, lo, hi); ok {
				p.Hits++
			}
		}
		if p.Periods >= need && float64(p.Hits) >= c.MinShare*float64(p.Periods) {
			found = append(found, p)
		}
	}
	slices.SortFunc(found, func(a, b Plan) int {
		if x, y := a.Hits*b.Periods, b.Hits*a.Periods; x != y {
			return y - x
		}
		return a.Start.Compare(b.Start)
	})
	var out []Plan
	for _, p := range found {
		if !slices.ContainsFunc(out, func(o Plan) bool { return p.Start.Before(o.End) && o.Start.Before(p.End) }) {
			out = append(out, p)
		}
	}
	return out
}

// firstIn returns the first of the sorted times within lo and hi inclusive.
func firstIn(sorted []time.Time, lo, hi time.Time) (time.Time, bool) {
	i, _ := slices.BinarySearchFunc(sorted, lo, time.Time.Compare)
	if i < len(sorted) && !sorted[i].After(hi) {
		return sorted[i], true
	}
	return time.Time{}, false
}
