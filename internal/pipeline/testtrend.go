package pipeline

import (
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

// TestTrend summarizes one test's recorded results. Skipped results never count as a pass or a fail.
type TestTrend struct {
	Runs    int
	Passed  int
	Failed  int
	Skipped int
	// Flips is the highest number of pass and fail changes between consecutive runs of one ref.
	Flips int
	// Flaky: one run saw a pass and a fail (a retry), one commit saw both across runs,
	// or Flips reached the threshold. One break and one fix is two changes.
	Flaky       bool
	FlakyReason string

	// NewlyFailing: failed in the latest run without passing in it, and the nearest earlier
	// result on that ref was a pass. A test never seen passing there is not newly failing.
	NewlyFailing bool
	// LastPass is the pass a newly failing test regressed from.
	LastPass *store.PipelineTestObservation
	// Last is the newest result.
	Last          store.PipelineTestObservation
	AvgDurationMS int64
}

type testOutcome int

const (
	outcomeNone testOutcome = iota
	outcomePass
	outcomeFail
)

func outcomeOf(status string) testOutcome {
	// ref: 1b7c47882703
	switch status {
	case store.TestPassed:
		return outcomePass
	case store.TestFailed, store.TestErrored:
		return outcomeFail
	}
	return outcomeNone
}

// AnalyzeTest applies the TestTrend rules. obs is ordered oldest run first. latest is the
// run new failures are judged against; nil skips that rule.
func AnalyzeTest(obs []store.PipelineTestObservation, latest *store.PipelineTestRun, flipThreshold int) TestTrend {
	t := TestTrend{Runs: len(obs)}
	if len(obs) == 0 {
		return t
	}
	t.Last = obs[len(obs)-1]
	lastByRef := map[string]testOutcome{}
	flips := map[string]int{}
	commits := map[string]testOutcome{}
	retried, sameCommit := false, ""
	var total, timed int64
	for _, o := range obs {
		out := outcomeOf(o.Status)
		retried = retried || o.Mixed
		if out == outcomeNone {
			t.Skipped++
			continue
		}
		total += o.DurationMS
		timed++
		if out == outcomePass {
			t.Passed++
		} else {
			t.Failed++
		}
		if prev := lastByRef[o.Ref]; prev != outcomeNone && prev != out {
			flips[o.Ref]++
			t.Flips = max(t.Flips, flips[o.Ref])
		}
		lastByRef[o.Ref] = out
		if o.CommitSHA == "" {
			continue
		}
		if prev := commits[o.CommitSHA]; prev != outcomeNone && prev != out && sameCommit == "" {
			sameCommit = o.CommitSHA
		}
		commits[o.CommitSHA] = out
	}
	if timed > 0 {
		t.AvgDurationMS = total / timed
	}
	switch {
	case retried:
		t.FlakyReason = "passed and failed within one run"
	case sameCommit != "":
		t.FlakyReason = "passed and failed on commit " + sameCommit[:min(12, len(sameCommit))]
	case flipThreshold > 0 && t.Flips >= flipThreshold:
		t.FlakyReason = fmt.Sprintf("changed between pass and fail %d times on one ref", t.Flips)
	}
	t.Flaky = t.FlakyReason != ""
	if latest != nil {
		t.NewlyFailing, t.LastPass = regressed(obs, *latest)
	}
	return t
}

func regressed(obs []store.PipelineTestObservation, latest store.PipelineTestRun) (bool, *store.PipelineTestObservation) {
	i := len(obs) - 1
	for i >= 0 && obs[i].RunID != latest.ID {
		i--
	}
	if i < 0 || obs[i].Mixed || outcomeOf(obs[i].Status) != outcomeFail {
		return false, nil
	}
	for j := i - 1; j >= 0; j-- {
		if obs[j].Ref != latest.Ref || outcomeOf(obs[j].Status) == outcomeNone {
			continue
		}
		if outcomeOf(obs[j].Status) != outcomePass {
			return false, nil
		}
		pass := obs[j]
		return true, &pass
	}
	return false, nil
}
