package resourceadvisor

import (
	"math"
	"time"
)

// AutoPolicy bounds what automatic apply may do. Bounds of 0 mean unbounded.
type AutoPolicy struct {
	MinMemoryBytes, MaxMemoryBytes int64
	MinNanoCPUs, MaxNanoCPUs       int64
	MaxStepPercent                 int
	MinData                        time.Duration
	Cooldown                       time.Duration
}

// AutoPlan is one bounded change automatic apply may make.
type AutoPlan struct {
	Action Action
}

const (
	autoNanoUnit   = int64(10_000_000) // 0.01 CPU
	autoMaxBackoff = 30 * day
	// autoMinCoveragePercent is the share of the window's time buckets that must hold samples.
	autoMinCoveragePercent = 75
)

// PlanAuto turns a finding into a bounded change, or says why it must not be applied.
func PlanAuto(f Finding, p AutoPolicy, th Thresholds) (AutoPlan, string) {
	// ref: 112586a63a39
	a := f.Action
	if a == nil || f.Resource.Kind != ResourceApp || (a.Type != ActionSetMemoryLimit && a.Type != ActionSetCPULimit) {
		return AutoPlan{}, "not an app limit change"
	}
	if a.Current <= 0 || a.Value <= 0 {
		return AutoPlan{}, "adding a first limit needs a manual apply"
	}
	ev := f.Evidence
	if time.Duration(ev.WindowSeconds)*time.Second < p.MinData || ev.Samples < int(p.MinData/time.Hour) || ev.Max <= 0 {
		return AutoPlan{}, "not enough data yet"
	}
	if !autoCovered(ev) {
		return AutoPlan{}, "usage history has too many gaps"
	}
	unit, lo, hi, headroom := int64(mib), p.MinMemoryBytes, p.MaxMemoryBytes, th.MemoryHeadroom
	if a.Type == ActionSetCPULimit {
		unit, lo, hi, headroom = autoNanoUnit, p.MinNanoCPUs, p.MaxNanoCPUs, th.CPUHeadroom
	}
	step := int64(float64(a.Current) * float64(p.MaxStepPercent) / 100)
	var next int64
	if a.Value < a.Current {
		floor := int64(math.Ceil(ev.Max * math.Max(headroom, 1)))
		next = max(a.Value, a.Current-step, lo, floor)
		next = (next + unit - 1) / unit * unit
		if next >= a.Current {
			return AutoPlan{}, "no room to lower within the bounds and the observed peak"
		}
	} else {
		next = min(a.Value, a.Current+step)
		if hi > 0 {
			next = min(next, hi)
		}
		next = next / unit * unit
		if next <= a.Current {
			return AutoPlan{}, "no room to raise within the bounds"
		}
	}
	out := *a
	out.Value = next
	return AutoPlan{Action: out}, ""
}

// autoCovered rejects history made of a few bursts; the series holds only buckets with samples.
func autoCovered(ev Evidence) bool {
	window := time.Duration(ev.WindowSeconds) * time.Second
	expected := int(window / max(time.Hour, window/evidencePoints))
	return expected > 0 && len(ev.Series)*100 >= expected*autoMinCoveragePercent
}

// AutoGate is what holds an app back right now, apart from its data.
type AutoGate struct {
	OptOut        bool
	FreezeReason  string
	OutsideWindow bool
	LastAppliedAt time.Time
	BackoffUntil  time.Time
}

// Blocked returns why no automatic change may happen at now, or "".
func (g AutoGate) Blocked(now time.Time, cooldown time.Duration) string {
	switch {
	case g.OptOut:
		return "opted out"
	case g.FreezeReason != "":
		return "deploy freeze: " + g.FreezeReason
	case g.OutsideWindow:
		return "outside the update window"
	case now.Before(g.BackoffUntil):
		return "backing off after a failed change"
	case !g.LastAppliedAt.IsZero() && now.Before(g.LastAppliedAt.Add(cooldown)):
		return "cooling down"
	}
	return ""
}

// AutoBackoff doubles the cooldown for every consecutive failure, capped at 30 days.
func AutoBackoff(cooldown time.Duration, failures int) time.Duration {
	d := cooldown
	for i := 0; i < failures && d < autoMaxBackoff; i++ {
		d *= 2
	}
	return min(d, autoMaxBackoff)
}
