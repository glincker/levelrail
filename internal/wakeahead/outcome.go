package wakeahead

import (
	"slices"
	"time"
)

// Results of one early wake.
const (
	ResultPending = "pending"
	ResultHit     = "hit"
	// ResultEarly is a visit that arrived before the app was ready.
	ResultEarly = "early"
	// ResultUnused is an early wake nobody visited.
	ResultUnused = "unused"
)

// Outcome is what happened after an early wake.
type Outcome struct {
	Plan    Plan
	Result  string
	VisitAt time.Time
}

// Measure compares a plan with the visits recorded since. readyAt is when the
// early wake became ready, zero when it never did.
func Measure(p Plan, readyAt time.Time, visits []time.Time, now time.Time) Outcome {
	// ref: 4046cc50fc47
	sorted := slices.Clone(visits)
	slices.SortFunc(sorted, time.Time.Compare)
	o := Outcome{Plan: p, Result: ResultPending}
	visit, ok := firstIn(sorted, p.WakeAt.Add(-p.End.Sub(p.Start)), p.End)
	switch {
	case ok:
		o.VisitAt, o.Result = visit, ResultHit
		if readyAt.IsZero() || visit.Before(readyAt) {
			o.Result = ResultEarly
		}
	case now.After(p.End):
		o.Result = ResultUnused
	}
	return o
}

// Score counts finished outcomes: early wakes a visitor did not wait for, out
// of all that finished.
func Score(outcomes []Outcome) (hits, finished int) {
	for _, o := range outcomes {
		if o.Result == ResultPending {
			continue
		}
		finished++
		if o.Result == ResultHit {
			hits++
		}
	}
	return hits, finished
}

// Paused reports whether the latest MaxMisses finished early wakes all missed
// within MissCooldown. outcomes are oldest first.
func Paused(outcomes []Outcome, now time.Time, c Config) bool {
	misses := 0
	var newest time.Time
	for i := len(outcomes) - 1; i >= 0 && misses < c.MaxMisses; i-- {
		switch outcomes[i].Result {
		case ResultPending:
			continue
		case ResultHit:
			return false
		}
		if misses == 0 {
			newest = outcomes[i].Plan.End
		}
		misses++
	}
	return c.MaxMisses > 0 && misses == c.MaxMisses && now.Sub(newest) < c.MissCooldown
}
