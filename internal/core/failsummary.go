package core

import "sync/atomic"

// Reasons a failure summary plan carries; the API reports them as the summary state.
const (
	FailureSummaryRun        = "run"
	FailureSummaryDisabled   = "disabled"
	FailureSummaryNoProvider = "no_provider"
	FailureSummaryNotFailed  = "not_failed"
	FailureSummaryNoEvidence = "no_evidence"
	FailureSummaryExists     = "exists"
)

// FailureSummaryFacts is what the server knows about one failed deploy before it asks a model.
type FailureSummaryFacts struct {
	Enabled            bool
	ProviderConfigured bool
	Failed             bool
	HasError           bool
	LogLines           int
	MaxLines           int
	Existing           bool
	Force              bool
}

// FailureSummaryPlan says whether to summarize and how many trailing log lines to send.
type FailureSummaryPlan struct {
	Run    bool
	Reason string
	Lines  int
}

// FailureSummaryDecider decides whether a failed deploy gets an AI summary.
type FailureSummaryDecider interface {
	DecideFailureSummary(f FailureSummaryFacts) FailureSummaryPlan
}

var failureSummaryDecider atomic.Pointer[FailureSummaryDecider]

// FailureSummaries returns the active decider.
func FailureSummaries() FailureSummaryDecider {
	if d := failureSummaryDecider.Load(); d != nil {
		return *d
	}
	return basicFailureSummaryDecider{}
}

// SetFailureSummaryDecider installs a decider; nil restores the built-in one.
func SetFailureSummaryDecider(d FailureSummaryDecider) {
	if d == nil {
		failureSummaryDecider.Store(nil)
		return
	}
	failureSummaryDecider.Store(&d)
}

type basicFailureSummaryDecider struct{}

// DecideFailureSummary runs only for an enabled, configured, failed deploy with some evidence.
func (basicFailureSummaryDecider) DecideFailureSummary(f FailureSummaryFacts) FailureSummaryPlan {
	switch {
	case !f.Enabled:
		return FailureSummaryPlan{Reason: FailureSummaryDisabled}
	case !f.ProviderConfigured:
		return FailureSummaryPlan{Reason: FailureSummaryNoProvider}
	case !f.Failed:
		return FailureSummaryPlan{Reason: FailureSummaryNotFailed}
	case f.LogLines == 0 && !f.HasError:
		return FailureSummaryPlan{Reason: FailureSummaryNoEvidence}
	case f.Existing && !f.Force:
		return FailureSummaryPlan{Reason: FailureSummaryExists}
	}
	lines := f.LogLines
	if f.MaxLines > 0 && lines > f.MaxLines {
		lines = f.MaxLines
	}
	return FailureSummaryPlan{Run: true, Reason: FailureSummaryRun, Lines: lines}
}
