package core

import "sync/atomic"

// Recovery readiness verdicts, worst first.
const (
	RecoveryOff      = "off"
	RecoveryStale    = "stale"
	RecoveryUnproven = "unproven"
	RecoveryReady    = "ready"
)

// RecoveryFacts is what is known about the control plane's off-box copies.
type RecoveryFacts struct {
	Enabled      bool // enabled with a destination and a recipient
	Behind       bool // newest copy is failed, overdue or behind
	DrillPassed  bool // a full restore drill passed and is not overdue
	EscrowStored bool // the operator confirmed the key escrow
}

// RecoveryJudge turns recovery facts into a verdict. It only reads.
type RecoveryJudge interface {
	Readiness(RecoveryFacts) string
}

var recoveryJudge atomic.Pointer[RecoveryJudge]

// Recovery returns the active recovery judge.
func Recovery() RecoveryJudge {
	// ref: 21df5815fe39
	if j := recoveryJudge.Load(); j != nil {
		return *j
	}
	return basicRecoveryJudge{}
}

// SetRecoveryJudge installs a judge; nil restores the built-in one.
func SetRecoveryJudge(j RecoveryJudge) {
	if j == nil {
		recoveryJudge.Store(nil)
		return
	}
	recoveryJudge.Store(&j)
}

type basicRecoveryJudge struct{}

// Readiness never answers ready for a fact that is missing.
func (basicRecoveryJudge) Readiness(f RecoveryFacts) string {
	switch {
	case !f.Enabled:
		return RecoveryOff
	case f.Behind:
		return RecoveryStale
	case !f.DrillPassed || !f.EscrowStored:
		return RecoveryUnproven
	}
	return RecoveryReady
}
