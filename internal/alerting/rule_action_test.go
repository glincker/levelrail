package alerting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type countRunner struct {
	n       int
	last    time.Time
	lastErr error
}

func (c *countRunner) LastRuleAction(context.Context, string) (time.Time, error) {
	return c.last, c.lastErr
}

func (c *countRunner) RunRuleAction(context.Context, string, string, string) (string, error) {
	c.n++
	return "ok", nil
}

func TestRuleActionRespectsSwitchAndCooldown(t *testing.T) {
	now := time.Now()
	e := &Engine{clock: func() time.Time { return now }, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	run := &countRunner{}
	on := false
	e.SetRuleActions(run, func(context.Context) bool { return on }, func(context.Context) time.Duration { return time.Minute })
	r := Rule{ID: "r1", Action: ActionRestartApp, ResourceID: "web"}
	ctx := context.Background()

	e.runRuleAction(ctx, r)
	on = true
	e.runRuleAction(ctx, r)
	e.runRuleAction(ctx, r)
	e.runRuleAction(ctx, Rule{ID: "r2"})
	now = now.Add(2 * time.Minute)
	e.runRuleAction(ctx, r)
	if run.n != 2 {
		t.Fatalf("ran %d times, want 2 (off, then once per cooldown)", run.n)
	}
}

func TestRuleActionCooldownSurvivesRestart(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		last time.Time
		err  error
		want int
	}{
		"never ran":             {want: 1},
		"ran within cooldown":   {last: now.Add(-time.Minute), want: 0},
		"ran before cooldown":   {last: now.Add(-time.Hour), want: 1},
		"last run is not known": {err: errors.New("db is locked"), want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := &Engine{clock: func() time.Time { return now }, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			run := &countRunner{last: tc.last, lastErr: tc.err}
			e.SetRuleActions(run, func(context.Context) bool { return true }, func(context.Context) time.Duration { return 30 * time.Minute })
			e.runRuleAction(context.Background(), Rule{ID: "r1", Action: ActionRestartApp, ResourceID: "app:web"})
			if run.n != tc.want {
				t.Fatalf("ran %d times, want %d", run.n, tc.want)
			}
		})
	}
}

func TestRuleActionPersistsAndStaysNullable(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	for id, act := range map[string]string{"a": ActionRedeployApp, "b": ""} {
		r := Rule{ID: id, Name: id, Kind: KindThreshold, ResourceID: "web", Metric: "cpu_percent", Comparator: GreaterThan, Threshold: 1, NotifyURL: "https://example.com/h", NotifyKind: NotifySlack, Enabled: true, Action: act}
		if err := db.SaveRule(ctx, r); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetRule(ctx, id)
		if err != nil || got.Action != act {
			t.Fatalf("rule %s action %q err %v, want %q", id, got.Action, err, act)
		}
	}
}
