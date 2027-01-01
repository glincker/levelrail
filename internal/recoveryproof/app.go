package recoveryproof

import "time"

// AppProof rolls up every database and volume an app needs to be recovered.
type AppProof struct {
	App   string
	State State
	// RecoveryDuration is nil unless every component has a measured restore.
	RecoveryDuration *time.Duration
	// RecoveryBasis says whether RecoveryDuration was measured as one run or added up.
	RecoveryBasis string
	// DataWindow is the widest component window, nil unless every component has one.
	DataWindow *time.Duration
	Components []Proof
}

// EvaluateApp rolls up the app's components. The caller lists all of them, so a missing one cannot hide.
func EvaluateApp(app string, components []Resource, rec Records, th Thresholds, now time.Time) AppProof {
	// ref: e5740d01a088
	out := AppProof{App: app, State: StateNotProven}
	if len(components) == 0 {
		return out
	}
	out.State = StateProven
	var total, window time.Duration
	timed, windowed := true, true
	for _, c := range components {
		p := Evaluate(c, rec, th, now)
		out.Components = append(out.Components, p)
		if rank(p.State) > rank(out.State) {
			out.State = p.State
		}
		if p.Recovery == nil {
			timed = false
		} else {
			total += p.Recovery.Duration
		}
		if p.Data == nil {
			windowed = false
		} else {
			window = max(window, p.Data.Window)
		}
	}
	if timed {
		out.RecoveryDuration, out.RecoveryBasis = &total, BasisMeasured
		if len(components) > 1 {
			out.RecoveryBasis = BasisSumOfSeparate
		}
	}
	if windowed {
		out.DataWindow = &window
	}
	return out
}

func rank(s State) int {
	switch s {
	case StateProven:
		return 0
	case StateStale:
		return 1
	case StateNotProven:
		return 2
	}
	return 3
}
