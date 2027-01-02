package wakeahead

import (
	"slices"
	"time"
)

// Upcoming returns the next start of each recurring window: daily ones within
// a day and weekly ones within a week, soonest first. It ignores Enabled, so
// it can report what wake ahead would do before anyone turns it on.
func Upcoming(h History, now time.Time, c Config) []Plan {
	// ref: 8d89096a7aed
	if h.From.IsZero() || len(h.Visits) == 0 || c.Window <= 0 {
		return nil
	}
	loc := c.Location
	if loc == nil {
		loc = time.UTC
	}
	visits := slices.Clone(h.Visits)
	slices.SortFunc(visits, time.Time.Compare)
	local := now.In(loc)
	var out []Plan
	collect := func(repeat string, step, lookback, need int) {
		horizon := local.AddDate(0, 0, step)
		for ahead := 0; ahead <= step; ahead++ {
			for _, p := range windows(visits, h.From, now, local.AddDate(0, 0, ahead), repeat, step, lookback, need, c) {
				if !p.Start.After(now) || p.Start.After(horizon) {
					continue
				}
				// A time already listed is not repeated, nor as weekly once it is daily.
				if !slices.ContainsFunc(out, func(o Plan) bool {
					if o.Repeat == RepeatDaily && repeat == RepeatWeekly {
						return clockGap(o.Start, p.Start) < c.Window
					}
					return p.Start.Before(o.End) && o.Start.Before(p.End)
				}) {
					out = append(out, p)
				}
			}
		}
	}
	collect(RepeatDaily, 1, c.Days, c.MinDays)
	collect(RepeatWeekly, 7, c.Weeks, c.MinWeeks)
	slices.SortFunc(out, func(a, b Plan) int { return a.Start.Compare(b.Start) })
	return out
}

// clockGap is how far apart two times of day are, across midnight if shorter.
func clockGap(a, b time.Time) time.Duration {
	of := func(t time.Time) time.Duration {
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	}
	gap := (of(a) - of(b)).Abs()
	return min(gap, 24*time.Hour-gap)
}
