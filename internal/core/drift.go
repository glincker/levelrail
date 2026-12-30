package core

import "sync/atomic"

// Drift classes a finding can carry.
const (
	DriftClassRuntime = "runtime"
	DriftClassRoute   = "route"
	DriftClassUnknown = "unknown"
)

// DriftJudge decides whether a drift finding may be offered a one step fix.
// It never executes anything.
type DriftJudge interface {
	OfferFix(class, reason string) bool
}

var driftJudge atomic.Pointer[DriftJudge]

// Drifts returns the active drift judge.
func Drifts() DriftJudge {
	// ref: 2449e47d090c
	if j := driftJudge.Load(); j != nil {
		return *j
	}
	return basicDriftJudge{}
}

// SetDriftJudge installs a judge; nil restores the built-in one.
func SetDriftJudge(j DriftJudge) {
	if j == nil {
		driftJudge.Store(nil)
		return
	}
	driftJudge.Store(&j)
}

type basicDriftJudge struct{}

// OfferFix fails closed: only the reasons an existing action repairs.
func (basicDriftJudge) OfferFix(class, reason string) bool {
	switch class {
	case DriftClassRuntime:
		return reason == "env_pending" || reason == "secret_pending" || reason == "config_pending"
	case DriftClassRoute:
		return reason == "route_missing" || reason == "route_stale"
	}
	return false
}
