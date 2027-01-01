package upgraderehearsal

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var testNow = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func testInput() Input {
	backup := func(id, status string, age time.Duration) store.BackupHistory {
		return store.BackupHistory{ID: id, DatabaseName: "db", Status: status, SizeBytes: 10, FinishedAt: testNow.Add(-age).Format(time.RFC3339)}
	}
	return Input{
		Source: Source{Name: "db", Engine: store.EnginePostgres, Version: "16"}, ToVersion: "17",
		Backups: []store.BackupHistory{
			backup("old", store.BackupStatusSucceeded, 3*time.Hour),
			backup("new", store.BackupStatusSucceeded, time.Hour),
			backup("broken", "failed", time.Minute),
		},
		MaxBackupAge: 24 * time.Hour, DataBytes: 100, FreeBytes: 210, Now: testNow,
	}
}

func TestBuildPlanRefusals(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Input)
		want string
	}{
		{"allowed", func(*Input) {}, ""},
		{"engine", func(in *Input) { in.Source.Engine = store.EngineRedis }, RefusedEngine},
		{"same major", func(in *Input) { in.ToVersion = "16" }, RefusedPath},
		{"downgrade", func(in *Input) { in.ToVersion = "15" }, RefusedPath},
		{"variant dropped", func(in *Input) { in.Source.Version = "16-pgvector" }, RefusedPath},
		{"no backup", func(in *Input) { in.Backups = nil }, RefusedNoBackup},
		{"stale", func(in *Input) { in.MaxBackupAge = time.Minute }, RefusedStale},
		{"size unknown", func(in *Input) { in.DataBytes = 0 }, RefusedUnknown},
		{"disk", func(in *Input) { in.FreeBytes = 209 }, RefusedDiskSpace},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := testInput()
			tc.edit(&in)
			p := BuildPlan(in)
			if tc.want == "" {
				if !p.Allowed() || p.BackupID != "new" {
					t.Fatalf("plan = %+v, want allowed with the latest successful backup", p)
				}
				return
			}
			if p.Allowed() || len(p.Refusals) != 1 || p.Refusals[0].Code != tc.want {
				t.Fatalf("refusals = %+v, want only %s", p.Refusals, tc.want)
			}
		})
	}
}

type fakeSandbox struct {
	failAt  Step
	cancel  context.CancelFunc
	calls   []Step
	copies  []Copy
	clock   time.Time
	destroy error
}

func (f *fakeSandbox) call(s Step, c Copy, took time.Duration) error {
	f.calls, f.copies, f.clock = append(f.calls, s), append(f.copies, c), f.clock.Add(took)
	if f.failAt == s {
		if f.cancel != nil {
			f.cancel()
		}
		return errors.New("boom")
	}
	return nil
}

func (f *fakeSandbox) Create(_ context.Context, c Copy) error { return f.call(StepCreate, c, 0) }
func (f *fakeSandbox) Restore(_ context.Context, c Copy, _ store.BackupHistory) error {
	return f.call(StepRestore, c, 2*time.Minute)
}
func (f *fakeSandbox) Upgrade(_ context.Context, c Copy, _ string) error {
	return f.call(StepUpgrade, c, 5*time.Minute)
}
func (f *fakeSandbox) Verify(_ context.Context, c Copy, _ string) error {
	return f.call(StepVerify, c, 0)
}
func (f *fakeSandbox) Destroy(ctx context.Context, c Copy) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = f.call(StepCleanup, c, 0)
	return f.destroy
}

func TestRunAlwaysCleansUpOnlyTheCopy(t *testing.T) {
	for _, failAt := range []Step{"", StepCreate, StepRestore, StepUpgrade, StepVerify} {
		t.Run(string(failAt), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := &fakeSandbox{failAt: failAt, cancel: cancel, clock: testNow}
			res, err := (&Runner{Sandbox: f, Now: func() time.Time { return f.clock }}).Run(ctx, BuildPlan(testInput()))
			if err != nil {
				t.Fatal(err)
			}
			want := StatusPassed
			if failAt != "" {
				want = StatusFailed
			}
			if res.Status != want || res.FailedStep != failAt || res.CleanupError != "" {
				t.Errorf("result = %+v", res)
			}
			if !slices.Contains(f.calls, StepCleanup) {
				t.Errorf("calls = %v, copy not destroyed", f.calls)
			}
			for _, c := range f.copies {
				if !strings.HasPrefix(c.Name, CopyPrefix) || c.Name != res.CopyName {
					t.Errorf("sandbox acted on %q", c.Name)
				}
			}
			if failAt == "" && (res.RestoreDuration != 2*time.Minute || res.UpgradeDuration != 5*time.Minute) {
				t.Errorf("restore %s, upgrade %s", res.RestoreDuration, res.UpgradeDuration)
			}
		})
	}
}

func TestRunReportsRefusalAndLeftoverCopy(t *testing.T) {
	f := &fakeSandbox{clock: testNow, destroy: errors.New("volume busy")}
	r := &Runner{Sandbox: f}
	in := testInput()
	in.Backups = nil
	res, err := r.Run(context.Background(), BuildPlan(in))
	if err != nil || res.Status != StatusRefused || len(f.calls) != 0 {
		t.Fatalf("refused run: %+v, %v, calls %v", res, err, f.calls)
	}
	res, err = r.Run(context.Background(), BuildPlan(testInput()))
	if err != nil || res.CleanupError != "volume busy" || res.CopyName == "" {
		t.Fatalf("leftover not reported: %+v, %v", res, err)
	}
}
