package squeeze

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostpressure"
)

func TestBuildReport(t *testing.T) {
	now := time.Now()
	idle := App{Name: "a", OptedIn: true, WakeOnRequest: true, LastActivity: now.Add(-time.Hour), MemoryBytes: 200 << 20, SampledAt: now}
	second, unknown := idle, idle
	second.Name = "b"
	unknown.Name, unknown.LastActivity = "c", time.Time{}
	in := Input{Now: now, State: hostpressure.StateOK, Host: hostpressure.Sample{MemTotal: 4 << 30, MemAvailable: 2 << 30, SwapFree: 1 << 30}, Apps: []App{idle, second, unknown}}

	got := BuildReport(Config{}, in, true)
	if len(got.Candidates) != 2 || got.ExpectedBytes != 400<<20 || got.HostState != hostpressure.StateOK {
		t.Fatalf("report = %+v, want a and b on a calm host", got)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Reason != ReasonUnknown {
		t.Errorf("skipped = %+v, want c as activity_unknown", got.Skipped)
	}
	if got := BuildReport(Config{}, in, false); got.Blocked != ReasonHostUnknown || len(got.Candidates) != 0 {
		t.Errorf("unknown host report = %+v", got)
	}
}
