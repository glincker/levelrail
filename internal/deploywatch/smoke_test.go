package deploywatch

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/deploysmoke"
	"github.com/glincker/levelrail/internal/store"
)

// scriptedSmoke answers each round with the next status, repeating the last.
type scriptedSmoke struct {
	script []string
	calls  int
	during func()
}

func (s *scriptedSmoke) Run(context.Context, store.DesiredService, []store.SmokeCheck, time.Duration, string) deploysmoke.Report {
	status := s.script[min(s.calls, len(s.script)-1)]
	s.calls++
	if s.during != nil {
		s.during()
	}
	return deploysmoke.Report{Status: status, Message: "1 of 1 smoke checks " + status}
}

func newSmokeFixture(t *testing.T, onFailure string, script ...string) (*watchFixture, *scriptedSmoke) {
	t.Helper()
	f := newWatchFixture(t, true)
	runner := &scriptedSmoke{script: script}
	f.watcher.Smoke = runner
	f.watcher.Defaults.SmokeAttempts = 2
	f.saveSmoke(t, onFailure, f.now.Add(-time.Hour))
	return f, runner
}

func (f *watchFixture) saveSmoke(t *testing.T, onFailure string, updatedAt time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := f.db.SaveDeploySmokeSettings(ctx, store.DeploySmokeSettings{
		ServiceName: "web", Enabled: true, OnFailure: onFailure, Checks: []store.SmokeCheck{{Path: "/health", Status: "200"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE deploy_smoke_settings SET updated_at = ?`, updatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func (f *watchFixture) ticks(n int) {
	for range n {
		f.watcher.Tick(context.Background())
	}
}

func (f *watchFixture) image(t *testing.T) string {
	t.Helper()
	svc, err := f.db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return svc.Image
}

func (f *watchFixture) smokeStatus(t *testing.T) string {
	t.Helper()
	runs, err := f.db.ListSmokeRuns(context.Background(), "dep_v2")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) == 0 {
		return ""
	}
	return runs[0].Status
}

func TestSmoke_RollsBackAfterFailuresInARow(t *testing.T) {
	f, runner := newSmokeFixture(t, store.SmokeOnFailureRollback, store.SmokeFailed)
	f.ticks(1)
	if f.smokeStatus(t) != "" || f.image(t) != "app:v2" {
		t.Fatal("one failed round must not decide anything")
	}
	f.ticks(1)
	if got := f.image(t); got != "x-rollback/web:dep_v1" {
		t.Fatalf("image = %q, want the pinned release", got)
	}
	bad, err := f.db.GetDeployAttempt(context.Background(), "dep_v2")
	if err != nil || bad.Status != store.DeployAttemptStatusFailed || bad.Reason != deploysafety.ReasonSmokeFailed {
		t.Errorf("attempt = %+v, %v, want failed for the smoke check", bad, err)
	}
	if !hasEvent(f.events(t), deploysafety.PhaseSmoke, deploysafety.StatusFailed, deploysafety.ReasonSmokeFailed) || f.smokeStatus(t) != store.SmokeFailed {
		t.Errorf("events = %+v", f.events(t))
	}
	f.ticks(2)
	if runner.calls != 2 || len(f.notes.msgs) != 1 {
		t.Errorf("calls = %d, notes = %v, want one verdict and one alert", runner.calls, f.notes.msgs)
	}
}

func TestSmoke_VerdictsThatKeepTheRelease(t *testing.T) {
	tests := []struct {
		name      string
		onFailure string
		script    []string
		want      string
		notes     int
	}{
		{"passed", store.SmokeOnFailureRollback, []string{store.SmokePassed}, store.SmokePassed, 0},
		{"recovered", store.SmokeOnFailureRollback, []string{store.SmokeFailed, store.SmokePassed}, store.SmokePassed, 0},
		{"notify only", store.SmokeOnFailureNotify, []string{store.SmokeFailed}, store.SmokeFailed, 1},
		{"app not reachable", store.SmokeOnFailureRollback, []string{store.SmokeSkipped}, store.SmokeSkipped, 1},
		{"app not reachable, notify only", store.SmokeOnFailureNotify, []string{store.SmokeSkipped}, store.SmokeSkipped, 0},
		{"unreachable breaks the streak", store.SmokeOnFailureRollback, []string{store.SmokeFailed, store.SmokeSkipped, store.SmokeFailed, store.SmokeSkipped}, "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, _ := newSmokeFixture(t, tt.onFailure, tt.script...)
			f.ticks(4)
			if got := f.smokeStatus(t); got != tt.want || f.image(t) != "app:v2" || len(f.notes.msgs) != tt.notes {
				t.Errorf("verdict = %q image = %q notes = %v, want %q and the release kept", got, f.image(t), f.notes.msgs, tt.want)
			}
		})
	}
}

func TestSmoke_UnknownContainerIsSkippedAndSaid(t *testing.T) {
	f, runner := newSmokeFixture(t, store.SmokeOnFailureRollback, store.SmokeFailed)
	if _, err := f.db.ExecContext(context.Background(), `UPDATE deploy_gate_events SET container_id = ''`); err != nil {
		t.Fatal(err)
	}
	f.ticks(3)
	if runner.calls != 0 || f.smokeStatus(t) != store.SmokeSkipped || f.image(t) != "app:v2" || len(f.notes.msgs) != 1 {
		t.Errorf("calls = %d verdict = %q image = %q notes = %v, want one alert and the release kept", runner.calls, f.smokeStatus(t), f.image(t), f.notes.msgs)
	}
}

func TestSmoke_ClearedWatchStillJudges(t *testing.T) {
	f, _ := newSmokeFixture(t, store.SmokeOnFailureRollback, store.SmokeFailed)
	f.watchEvent(t, deploysafety.StatusPassed)
	f.ticks(2)
	if got := f.image(t); got != "x-rollback/web:dep_v1" {
		t.Errorf("image = %q, want the pinned release", got)
	}
}

func (f *watchFixture) watchEvent(t *testing.T, status string) {
	t.Helper()
	if err := f.db.RecordGateEvent(context.Background(), store.DeployGateEvent{DeployAttemptID: "dep_v2", ServiceName: "web", Phase: deploysafety.PhaseWatch, Status: status, At: f.now}); err != nil {
		t.Fatal(err)
	}
}

func TestSmoke_NeverJudgesTheWrongRelease(t *testing.T) {
	ctx := context.Background()
	newer := func(f *watchFixture, t *testing.T) {
		t.Helper()
		if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_v3", ServiceName: "web", Image: "app:v2", Status: store.DeployAttemptStatusRunning, StartedAt: f.now}); err != nil {
			t.Fatal(err)
		}
	}
	// onDeciding runs change while the app is asked for the deciding round.
	onDeciding := func(r *scriptedSmoke, change func()) {
		r.during = func() {
			if r.calls == 2 {
				change()
			}
		}
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, f *watchFixture, r *scriptedSmoke)
	}{
		{"checks turned on after the cutover", func(t *testing.T, f *watchFixture, _ *scriptedSmoke) {
			f.saveSmoke(t, store.SmokeOnFailureRollback, f.now)
		}},
		{"another image is deployed", func(t *testing.T, f *watchFixture, _ *scriptedSmoke) {
			svc, err := f.db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			svc.Image = "app:v3"
			if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
				t.Fatal(err)
			}
		}},
		{"a deploy is running", func(t *testing.T, f *watchFixture, _ *scriptedSmoke) { newer(f, t) }},
		{"a deploy starts while the app is asked", func(t *testing.T, f *watchFixture, r *scriptedSmoke) {
			onDeciding(r, func() { newer(f, t) })
		}},
		{"checks are turned off while the app is asked", func(t *testing.T, f *watchFixture, r *scriptedSmoke) {
			onDeciding(r, func() {
				if err := f.db.SaveDeploySmokeSettings(ctx, store.DeploySmokeSettings{ServiceName: "web", OnFailure: store.SmokeOnFailureRollback, Checks: []store.SmokeCheck{{Path: "/health", Status: "200"}}}); err != nil {
					t.Error(err)
				}
			})
		}},
		{"changed to notify while the app is asked", func(t *testing.T, f *watchFixture, r *scriptedSmoke) {
			onDeciding(r, func() { f.saveSmoke(t, store.SmokeOnFailureNotify, f.now) })
		}},
		{"the watch is stopped while the app is asked", func(t *testing.T, f *watchFixture, r *scriptedSmoke) {
			onDeciding(r, func() { f.watchEvent(t, deploysafety.StatusStopped) })
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, runner := newSmokeFixture(t, store.SmokeOnFailureRollback, store.SmokeFailed)
			tt.setup(t, f, runner)
			f.ticks(3)
			if got := f.smokeStatus(t); got != "" || strings.Contains(f.image(t), "rollback") || len(f.notes.msgs) != 0 {
				t.Errorf("verdict = %q image = %q notes = %v, want nothing done", got, f.image(t), f.notes.msgs)
			}
		})
	}
}
