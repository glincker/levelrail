package janitor

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRunner struct {
	plan    Report
	real    []Options
	hist    []Report
	clock   *time.Time
	histErr error
}

func (f *fakeRunner) Run(_ context.Context, o Options) (Report, error) {
	if o.DryRun {
		return f.plan, nil
	}
	f.real = append(f.real, o)
	rep := Report{StartedAt: *f.clock, Trigger: TriggerAutopilot, ReclaimedBytes: 1 << 30}
	f.hist = append([]Report{rep}, f.hist...)
	return rep, nil
}

func (f *fakeRunner) History(context.Context, int) ([]Report, error) { return f.hist, f.histErr }

func TestAutopilotRespectsCapCooldownAndNeverDeleteClasses(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	plan := Report{FreePercent: 5, Stages: []StageResult{
		{Stage: StageImages, Items: []Item{
			{Name: "bigimg", SizeBytes: 3 << 30, Action: ActionWouldRemove},
			{Name: "smallimg", SizeBytes: 1 << 30, Action: ActionWouldRemove},
			{Name: "appimg", SizeBytes: 1 << 30, Action: ActionKept},
		}},
		{Stage: StageBuildCache, Items: []Item{{Name: "up to 4 cache records", SizeBytes: 500 << 20, Action: ActionWouldRemove}}},
		{Stage: StageVolumes, Items: []Item{{Name: "named-data-volume", SizeBytes: 9 << 30, Action: ActionWouldRemove}}},
	}}
	fr := &fakeRunner{plan: plan, clock: &now}
	set := AutopilotSettings{Enabled: true, ThresholdFreePercent: 12, MaxReclaimBytes: 2 << 30, Cooldown: time.Hour, CacheMaxAge: 7 * 24 * time.Hour}
	var audits []string
	ap := NewAutopilot(AutopilotDeps{Runner: fr, Settings: func(context.Context) AutopilotSettings { return set },
		Audit: func(_ context.Context, a, d string) { audits = append(audits, a+d) }, Now: func() time.Time { return now }})

	res, err := ap.Run(context.Background(), false, true)
	if err != nil || res.Outcome != OutcomeRan {
		t.Fatalf("outcome = %q, err %v", res.Outcome, err)
	}
	if len(fr.real) != 1 {
		t.Fatalf("real runs = %d", len(fr.real))
	}
	var total int
	for _, s := range fr.real[0].Items {
		if s.Stage != StageImages && s.Stage != StageBuildCache {
			t.Fatalf("stage %q selected", s.Stage)
		}
		for _, n := range s.Names {
			total++
			if n == "bigimg" || n == "named-data-volume" || n == "appimg" {
				t.Fatalf("%q must not be selected", n)
			}
		}
	}
	if total != 2 {
		t.Fatalf("selected %d items, want smallimg and the cache aggregate", total)
	}
	if len(audits) != 2 {
		t.Fatalf("audit rows = %d, want one per class", len(audits))
	}

	now = now.Add(10 * time.Minute)
	if res, _ = ap.Run(context.Background(), false, true); res.Outcome != OutcomeCooldown || len(fr.real) != 1 {
		t.Fatalf("cooldown run: outcome %q, real runs %d", res.Outcome, len(fr.real))
	}

	now = now.Add(2 * time.Hour)
	fr.plan.FreePercent = 40
	if res, _ = ap.Run(context.Background(), false, true); res.Outcome != OutcomeIdle || len(fr.real) != 1 {
		t.Fatalf("above threshold: outcome %q", res.Outcome)
	}

	set.Enabled = false
	if res, _ = ap.Run(context.Background(), false, false); res.Outcome != OutcomeDisabled || len(fr.real) != 1 {
		t.Fatalf("disabled real run: outcome %q", res.Outcome)
	}
	if res, _ = ap.Run(context.Background(), true, false); res.Outcome != OutcomeDryRun || len(fr.real) != 1 {
		t.Fatalf("disabled dry run: outcome %q", res.Outcome)
	}
}

func TestAutopilotFailsClosedWhenHistoryIsUnreadable(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	plan := Report{FreePercent: 5, Stages: []StageResult{{Stage: StageImages, Items: []Item{{Name: "img", SizeBytes: 1 << 20, Action: ActionWouldRemove}}}}}
	fr := &fakeRunner{plan: plan, clock: &now, histErr: errors.New("db down")}
	ap := NewAutopilot(AutopilotDeps{Runner: fr, Now: func() time.Time { return now },
		Settings: func(context.Context) AutopilotSettings {
			return AutopilotSettings{Enabled: true, ThresholdFreePercent: 12, MaxReclaimBytes: 1 << 30, Cooldown: time.Hour}
		}})
	res, err := ap.Run(context.Background(), false, true)
	if err == nil || res.Outcome != OutcomeFailed || len(fr.real) != 0 {
		t.Fatalf("outcome %q err %v real runs %d, want a refusal without removal", res.Outcome, err, len(fr.real))
	}
}
