package squeeze

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/hostpressure"
)

var testNow = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func idleApp(name string, idle time.Duration) App {
	return App{Name: name, OptedIn: true, WakeOnRequest: true, LastActivity: testNow.Add(-idle), MemoryBytes: 512 << 20, SampledAt: testNow}
}

func pressured(apps ...App) Input {
	return Input{Now: testNow, State: hostpressure.StateWarn, Apps: apps,
		Host: hostpressure.Sample{MemTotal: 8 << 30, MemAvailable: 512 << 20, SwapTotal: 2 << 30, SwapFree: 2 << 30}}
}

func TestDecideExclusions(t *testing.T) {
	cases := map[string]struct {
		mutate func(*App)
		want   Reason
	}{
		"database":     {func(a *App) { a.Database = true }, ReasonDatabase},
		"not opted in": {func(a *App) { a.OptedIn = false }, ReasonNotOptedIn},
		"no wake":      {func(a *App) { a.WakeOnRequest = false }, ReasonNoWake},
		"deploying":    {func(a *App) { a.OperationInFlight = true }, ReasonBusy},
		"connected":    {func(a *App) { a.OpenConnections = 1 }, ReasonConnections},
		"dependents":   {func(a *App) { a.AwakeDependents = true }, ReasonDependents},
		"canary":       {func(a *App) { a.CanaryTarget = true }, ReasonCanary},
		"unknown":      {func(a *App) { a.LastActivity = time.Time{} }, ReasonUnknown},
		"active":       {func(a *App) { a.LastActivity = testNow.Add(-time.Minute) }, ReasonActive},
		"just woke":    {func(a *App) { a.LastWake = testNow.Add(-time.Minute) }, ReasonCooldown},
		"stale":        {func(a *App) { a.SampledAt = testNow.Add(-time.Hour) }, ReasonStale},
		"small":        {func(a *App) { a.MemoryBytes = 1 }, ReasonSmall},
		"done":         {func(a *App) { a.Paused, a.Reclaimed = true, true }, ReasonSqueezed},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			a := idleApp("web", time.Hour)
			tc.mutate(&a)
			p := Decide(Config{Enabled: true}, pressured(a))
			if len(p.Candidates) != 0 || len(p.Skipped) != 1 || p.Skipped[0].Reason != tc.want {
				t.Fatalf("got %+v, want skip %s", p, tc.want)
			}
		})
	}
}

func TestDecideBlocked(t *testing.T) {
	calm := pressured(idleApp("web", time.Hour))
	calm.State = hostpressure.StateOK
	noSwap := pressured(idleApp("web", time.Hour))
	noSwap.Host.SwapFree = 0
	on := ConfigFromEnv(func(k string) string { return map[string]string{EnvEnabled: "true"}[k] })
	off := ConfigFromEnv(func(string) string { return "" })
	cases := []struct {
		cfg  Config
		in   Input
		want Reason
	}{
		{off, pressured(idleApp("web", time.Hour)), ReasonDisabled},
		{on, calm, ReasonNoPressure},
		{on, noSwap, ReasonNoSwap},
	}
	for _, tc := range cases {
		if p := Decide(tc.cfg, tc.in); p.Blocked != tc.want || len(p.Candidates) != 0 {
			t.Errorf("got %+v, want blocked %s", p, tc.want)
		}
	}
}

func TestDecideOrderAndLimits(t *testing.T) {
	in := pressured(idleApp("newer", time.Hour), idleApp("oldest", 5*time.Hour), idleApp("middle", 2*time.Hour))
	p := Decide(Config{Enabled: true, MaxPerPass: 2}, in)
	if len(p.Candidates) != 2 || p.Candidates[0].App != "oldest" || p.Candidates[1].App != "middle" {
		t.Fatalf("candidates %+v", p.Candidates)
	}
	in.Host.SwapFree = 600 << 20
	p = Decide(Config{Enabled: true, MaxPerPass: 3}, in)
	if p.ExpectedBytes != 600<<20 {
		t.Fatalf("expected bytes %d must stay within free swap", p.ExpectedBytes)
	}
}

func TestMeasure(t *testing.T) {
	p := Plan{ExpectedBytes: 300, Candidates: []Candidate{{App: "a", ExpectedBytes: 200}, {App: "gone", ExpectedBytes: 100}}}
	k0, k1 := int64(3), int64(4)
	r := Measure(p,
		Reading{HostAvailableBytes: 1000, OOMKills: &k0, AppBytes: map[string]int64{"a": 250, "gone": 100}},
		Reading{HostAvailableBytes: 1100, OOMKills: &k1, AppBytes: map[string]int64{"a": 100}})
	if r.FreedBytes != 150 || r.Unmeasured != 1 || r.HostAvailableDelta != 100 || r.OOMKillsDelta == nil || *r.OOMKillsDelta != 1 {
		t.Fatalf("result %+v", r)
	}
}
