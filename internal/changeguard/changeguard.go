// Package changeguard judges whether a config change broke a running app, from
// health samples on both sides of it. It decides only and never reverts.
package changeguard

import (
	"fmt"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/configrev"
	"github.com/glincker/levelrail/internal/deploysafety"
)

// Verdict is the judgement on one change.
type Verdict string

// Verdicts.
const (
	VerdictOK         Verdict = "ok"
	VerdictSuspect    Verdict = "suspect"
	VerdictCannotTell Verdict = "cannot_tell"
)

// Change records one applied config change.
type Change struct {
	App              string
	Revision         int
	PreviousRevision int
	// AppliedAt is when the running containers got the change, not when it was saved.
	AppliedAt time.Time
	// Changes carries names and masked values only, as configrev.Diff returns them.
	Changes []configrev.FieldChange
}

// Smoke is the outcome of the app's smoke checks at one sample.
type Smoke int

// Smoke outcomes. SmokeNotRun is the zero value.
const (
	SmokeNotRun Smoke = iota
	SmokePassed
	SmokeFailed
)

// Sample is what was observed over the interval ending at At. Restarts, Requests
// and Errors5xx count that interval only. Leave out an interval spanning the apply.
type Sample struct {
	At        time.Time
	Restarts  int
	OOMKilled bool
	Exited    bool
	Requests  float64
	Errors5xx float64
	Smoke     Smoke
}

// Result is the verdict and what it rests on.
type Result struct {
	Verdict Verdict `json:"verdict"`
	// Final is false while more samples could still change the verdict.
	Final bool `json:"final"`
	// Seconds runs from the apply to the sample that decided, or to the latest one.
	Seconds float64 `json:"seconds"`
	// Reason is a deploysafety watch reason on a suspect verdict, where one fits.
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message"`
}

// ReasonSmoke marks a change after which the smoke checks kept failing.
const ReasonSmoke = "ConfigChangeSmokeFailed"

type totals struct {
	restarts           int
	oom, exited        bool
	requests, errors   float64
	smokeOK, smokeFail bool
}

func (t *totals) add(s Sample) {
	// ref: 001297ed72cc
	t.restarts += s.Restarts
	t.oom = t.oom || s.OOMKilled
	t.exited = t.exited || s.Exited
	t.requests += s.Requests
	t.errors += s.Errors5xx
	t.smokeOK = t.smokeOK || s.Smoke == SmokePassed
	t.smokeFail = t.smokeFail || s.Smoke == SmokeFailed
}

func (t totals) crashed() bool { return t.oom || t.exited || t.restarts > 0 }

func (t totals) errorRateOver(cfg deploysafety.Effective) bool {
	return t.requests > 0 && t.errors/t.requests >= cfg.WatchErrorRate
}

func enoughTraffic(t totals, cfg deploysafety.Effective) bool {
	return cfg.WatchErrorRate > 0 && t.requests > 0 && t.requests >= float64(cfg.WatchMinRequests)
}

// Judge compares the samples up to the apply with those after it, using the
// deploy watch settings. cfg.AutoRollback is ignored: nothing is reverted here.
func Judge(c Change, before, after []Sample, cfg deploysafety.Effective) Result {
	switch {
	case cfg.WatchWindow <= 0 || cfg.WatchMode == deploysafety.WatchModeOff:
		return cannot(true, 0, "watching is off for this app")
	case c.AppliedAt.IsZero():
		return cannot(false, 0, "the change has not been applied")
	case len(c.Changes) == 0:
		return cannot(true, 0, "the change record lists no difference")
	}

	var base totals
	baseSamples := 0
	for _, s := range before {
		if !s.At.After(c.AppliedAt) {
			base.add(s)
			baseSamples++
		}
	}
	end := c.AppliedAt.Add(cfg.WatchWindow)
	post := make([]Sample, 0, len(after))
	for _, s := range after {
		if s.At.After(c.AppliedAt) && !s.At.After(end) {
			post = append(post, s)
		}
	}
	slices.SortStableFunc(post, func(a, b Sample) int { return a.At.Compare(b.At) })
	// A sample past the window closes it even though it is not judged.
	closed := slices.ContainsFunc(after, func(s Sample) bool { return !s.At.Before(end) })

	if len(post) == 0 {
		return cannot(closed, 0, "no samples since the change")
	}
	last := post[len(post)-1].At.Sub(c.AppliedAt).Seconds()
	if baseSamples == 0 {
		return cannot(closed, last, "no samples from before the change to compare with")
	}

	need := max(cfg.SmokeAttempts, 1)
	var now totals
	smokeStreak := 0
	for _, s := range post {
		now.add(s)
		switch s.Smoke {
		case SmokeFailed:
			smokeStreak++
		case SmokePassed:
			smokeStreak = 0
		case SmokeNotRun:
		}
		secs := s.At.Sub(c.AppliedAt).Seconds()
		if reason, msg := tripped(base, now, smokeStreak >= need, cfg); msg != "" {
			return Result{Verdict: VerdictSuspect, Final: true, Seconds: secs, Reason: reason, Message: msg}
		}
	}

	switch {
	case !closed:
		return cannot(false, last, "no failure so far and the watch window is still open")
	case len(post) < need:
		return cannot(true, last, fmt.Sprintf("only %d samples since the change, %d needed", len(post), need))
	case base.crashed() || (base.smokeFail && !base.smokeOK) || (enoughTraffic(base, cfg) && base.errorRateOver(cfg)):
		return cannot(true, last, "the app was already unhealthy before the change")
	case now.crashed():
		return cannot(true, last, "a container restarted or exited, below the limit")
	case smokeStreak > 0:
		return cannot(true, last, "a smoke check was failing at the end of the window")
	case enoughTraffic(now, cfg) && now.errorRateOver(cfg):
		return cannot(true, last, "5xx is high but there was too little traffic before the change to call it a rise")
	}
	traffic := enoughTraffic(now, cfg) && enoughTraffic(base, cfg)
	smoke := now.smokeOK && base.smokeOK
	if !traffic && !smoke {
		return cannot(true, last, "too little traffic and no smoke check on both sides of the change")
	}
	return Result{Verdict: VerdictOK, Final: true, Seconds: last, Message: "no failure signal in the watch window"}
}

// tripped reports a failure that the samples before the change did not show.
func tripped(base, now totals, smokeDown bool, cfg deploysafety.Effective) (reason, message string) {
	if !base.crashed() {
		if now.oom {
			return deploysafety.ReasonWatchOOMKilled, "a container was OOM-killed after the change"
		}
		restarts := now.restarts
		if now.exited {
			restarts++
		}
		if cfg.WatchMaxRestarts > 0 && restarts >= cfg.WatchMaxRestarts {
			if now.restarts == 0 {
				return deploysafety.ReasonWatchExited, "a container exited after the change"
			}
			return deploysafety.ReasonWatchCrashloop,
				fmt.Sprintf("containers restarted %d times after the change (limit %d)", now.restarts, cfg.WatchMaxRestarts)
		}
	}
	if smokeDown && base.smokeOK && !base.smokeFail {
		return ReasonSmoke, "smoke checks passed before the change and keep failing after it"
	}
	if enoughTraffic(base, cfg) && !base.errorRateOver(cfg) && enoughTraffic(now, cfg) && now.errorRateOver(cfg) {
		return deploysafety.ReasonWatchErrorRate, fmt.Sprintf("5xx rose from %.0f%% to %.0f%% of %d requests",
			base.errors/base.requests*100, now.errors/now.requests*100, int(now.requests))
	}
	return "", ""
}

func cannot(final bool, seconds float64, message string) Result {
	return Result{Verdict: VerdictCannotTell, Final: final, Seconds: seconds, Message: message}
}
