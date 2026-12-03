package resourceadvisor

import (
	"testing"
	"time"
)

func autoFinding(current, value int64, peak float64, hours int) Finding {
	return Finding{
		Resource: Ref{Kind: ResourceApp, Name: "web"},
		Action:   &Action{Type: ActionSetMemoryLimit, Current: current, Value: value},
		Evidence: Evidence{WindowSeconds: int64(hours) * 3600, Samples: hours * 10, Max: peak, Series: make([]Point, min(hours, 168))},
	}
}

func TestPlanAuto(t *testing.T) {
	th := DefaultThresholds()
	p := AutoPolicy{MinMemoryBytes: 64 * mib, MaxMemoryBytes: 2048 * mib, MaxStepPercent: 25, MinData: 72 * time.Hour}
	cases := []struct {
		name string
		f    Finding
		want int64
	}{
		{"step limits lowering", autoFinding(1000*mib, 200*mib, 100*mib, 100), 750 * mib},
		{"step limits raising", autoFinding(1000*mib, 2000*mib, 990*mib, 100), 1250 * mib},
		{"max bound caps raising", autoFinding(1900*mib, 4000*mib, 1800*mib, 100), 2048 * mib},
		{"min bound floors lowering", autoFinding(70*mib, 20*mib, 10*mib, 100), 64 * mib},
		{"peak headroom floors lowering", autoFinding(1000*mib, 200*mib, 640*mib, 100), 832 * mib},
		{"peak leaves no room", autoFinding(1000*mib, 200*mib, 900*mib, 100), 0},
		{"thin data", autoFinding(1000*mib, 200*mib, 100*mib, 24), 0},
		{"first limit stays manual", autoFinding(0, 200*mib, 100*mib, 100), 0},
		{"at max", autoFinding(2048*mib, 4000*mib, 2000*mib, 100), 0},
	}
	for _, c := range cases {
		plan, why := PlanAuto(c.f, p, th)
		if plan.Action.Value != c.want || (c.want == 0) == (why == "") {
			t.Errorf("%s: value %d why %q, want %d", c.name, plan.Action.Value, why, c.want)
		}
	}
}

func TestPlanAutoNeedsCoverage(t *testing.T) {
	f := autoFinding(1000*mib, 200*mib, 100*mib, 100)
	start := time.Now().Add(-100 * time.Hour)
	f.Evidence.Series = evidenceSeries([]Sample{{At: start, Value: 1}, {At: start.Add(100 * time.Hour), Value: 1}})
	if _, why := PlanAuto(f, AutoPolicy{MaxStepPercent: 25, MinData: 72 * time.Hour}, DefaultThresholds()); why == "" {
		t.Fatal("two bursts far apart passed the data gate")
	}
}

func TestAutoGateAndBackoff(t *testing.T) {
	now := time.Now()
	for name, g := range map[string]AutoGate{
		"opt out": {OptOut: true}, "lock": {FreezeReason: "emergency lock"}, "window": {OutsideWindow: true},
		"cooldown": {LastAppliedAt: now.Add(-time.Hour)}, "backoff": {BackoffUntil: now.Add(time.Hour)},
	} {
		if g.Blocked(now, 24*time.Hour) == "" {
			t.Errorf("%s: want blocked", name)
		}
	}
	if why := (AutoGate{LastAppliedAt: now.Add(-25 * time.Hour)}).Blocked(now, 24*time.Hour); why != "" {
		t.Errorf("after cooldown: %q", why)
	}
	if got := AutoBackoff(24*time.Hour, 2); got != 96*time.Hour {
		t.Errorf("backoff = %s", got)
	}
	if got := AutoBackoff(24*time.Hour, 50); got != 30*day {
		t.Errorf("backoff cap = %s", got)
	}
}
