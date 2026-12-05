// Package deliverystats computes delivery metrics from deploy history.
//
// A change is a finished deploy of new work; a rollback is a recovery. A change
// failed when it finished failed or a rollback later replaced it.
package deliverystats

import (
	"slices"
	"sort"
	"time"
)

// Reasons a metric has no value.
const (
	UnknownNoDeploys     = "no_finished_deploys"
	UnknownFewSamples    = "not_enough_samples"
	UnknownNoCommitTime  = "commit_time_unknown"
	UnknownNoFailures    = "no_failures"
	UnknownNotRestored   = "not_restored_yet"
	UnknownWindowTooThin = "window_too_short"
)

// Attempt is one finished deploy attempt.
type Attempt struct {
	App        string
	CommitSHA  string
	Succeeded  bool
	Rollback   bool
	FinishedAt time.Time
	// CommitAt is zero when the commit time is not known.
	CommitAt time.Time
}

// Options bounds a computation.
type Options struct {
	Since, Until time.Time
	// MinSamples is the fewest samples a rate or median needs.
	MinSamples int
}

// Metric has a nil Value when there is not enough data to state one.
type Metric struct {
	Value   *float64 `json:"value"`
	Samples int      `json:"samples"`
	Unknown string   `json:"unknown_reason,omitempty"`
}

// Result holds the four delivery metrics for a set of attempts.
type Result struct {
	Deployments   int `json:"deployments"`
	Changes       int `json:"changes"`
	FailedChanges int `json:"failed_changes"`
	Rollbacks     int `json:"rollbacks"`
	OpenFailures  int `json:"open_failures"`
	// DeployFrequency is successful changes per day.
	DeployFrequency Metric `json:"deploy_frequency_per_day"`
	// LeadTime is the median seconds from commit time to a successful deploy.
	LeadTime Metric `json:"lead_time_seconds"`
	// ChangeFailureRate is failed changes divided by changes, 0 to 1.
	ChangeFailureRate Metric `json:"change_failure_rate"`
	// TimeToRestore is the median seconds from a failed change to the next successful deploy.
	TimeToRestore Metric `json:"time_to_restore_seconds"`
}

type tally struct {
	r        Result
	leads    []float64
	restores []float64
}

// Compute aggregates attempts that finished inside the window, across apps.
func Compute(attempts []Attempt, o Options) Result {
	// ref: 14b94c95248a
	var t tally
	for _, list := range groupByApp(attempts, o) {
		t.add(list)
	}
	return t.result(o)
}

// ComputeByApp returns one Result for every app with an attempt in the window.
func ComputeByApp(attempts []Attempt, o Options) map[string]Result {
	out := map[string]Result{}
	for app, list := range groupByApp(attempts, o) {
		var t tally
		t.add(list)
		out[app] = t.result(o)
	}
	return out
}

func groupByApp(attempts []Attempt, o Options) map[string][]Attempt {
	out := map[string][]Attempt{}
	for _, a := range attempts {
		if a.FinishedAt.Before(o.Since) || a.FinishedAt.After(o.Until) {
			continue
		}
		out[a.App] = append(out[a.App], a)
	}
	for _, list := range out {
		sort.SliceStable(list, func(i, j int) bool { return list[i].FinishedAt.Before(list[j].FinishedAt) })
	}
	return out
}

// add folds one app's attempts, oldest first.
func (t *tally) add(list []Attempt) {
	failed := make([]bool, len(list))
	lastGood := -1
	for i, a := range list {
		switch {
		case a.Rollback && a.Succeeded:
			if lastGood >= 0 {
				failed[lastGood] = true
				lastGood = -1
			}
		case !a.Rollback && a.Succeeded:
			lastGood = i
		case !a.Rollback:
			failed[i] = true
			// The failed change is what a following rollback recovers, not the older good deploy.
			lastGood = -1
		}
	}
	var downSince time.Time
	shipped := map[string]bool{}
	for i, a := range list {
		if a.Rollback {
			t.r.Rollbacks++
		} else {
			t.r.Changes++
			if failed[i] {
				t.r.FailedChanges++
			}
			if a.Succeeded {
				t.r.Deployments++
				if a.CommitSHA != "" && !a.CommitAt.IsZero() && !shipped[a.CommitSHA] && !a.FinishedAt.Before(a.CommitAt) {
					t.leads = append(t.leads, a.FinishedAt.Sub(a.CommitAt).Seconds())
				}
				shipped[a.CommitSHA] = true
			}
		}
		switch {
		case failed[i]:
			if downSince.IsZero() {
				downSince = a.FinishedAt
			}
		case a.Succeeded && !downSince.IsZero():
			t.restores = append(t.restores, a.FinishedAt.Sub(downSince).Seconds())
			downSince = time.Time{}
		}
	}
	if !downSince.IsZero() {
		t.r.OpenFailures++
	}
}

func (t *tally) result(o Options) Result {
	r := t.r
	minSamples := max(o.MinSamples, 1)
	days := o.Until.Sub(o.Since).Hours() / 24
	if r.Changes == 0 {
		r.DeployFrequency = Metric{Unknown: UnknownNoDeploys}
		r.ChangeFailureRate = Metric{Unknown: UnknownNoDeploys}
	} else {
		if days < 1 {
			r.DeployFrequency = Metric{Samples: r.Deployments, Unknown: UnknownWindowTooThin}
		} else {
			r.DeployFrequency = known(float64(r.Deployments)/days, r.Deployments)
		}
		if r.Changes < minSamples {
			r.ChangeFailureRate = Metric{Samples: r.Changes, Unknown: UnknownFewSamples}
		} else {
			r.ChangeFailureRate = known(float64(r.FailedChanges)/float64(r.Changes), r.Changes)
		}
	}
	switch {
	case r.Deployments == 0:
		r.LeadTime = Metric{Unknown: UnknownNoDeploys}
	case len(t.leads) == 0:
		r.LeadTime = Metric{Unknown: UnknownNoCommitTime}
	default:
		r.LeadTime = medianMetric(t.leads, minSamples)
	}
	switch {
	case len(t.restores) > 0:
		r.TimeToRestore = medianMetric(t.restores, minSamples)
	case r.OpenFailures > 0:
		r.TimeToRestore = Metric{Unknown: UnknownNotRestored}
	case r.Changes == 0:
		r.TimeToRestore = Metric{Unknown: UnknownNoDeploys}
	default:
		r.TimeToRestore = Metric{Unknown: UnknownNoFailures}
	}
	return r
}

func known(v float64, samples int) Metric { return Metric{Value: &v, Samples: samples} }

func medianMetric(values []float64, minSamples int) Metric {
	if len(values) < minSamples {
		return Metric{Samples: len(values), Unknown: UnknownFewSamples}
	}
	s := slices.Clone(values)
	slices.Sort(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + m) / 2
	}
	return known(m, len(s))
}
