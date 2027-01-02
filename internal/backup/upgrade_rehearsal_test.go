package backup

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgraderehearsal"
)

type rehearsalStoreFake struct {
	history  []store.BackupHistory
	instance *string
}

func (f rehearsalStoreFake) GetDesiredDatabase(_ context.Context, name string) (*store.DesiredDatabase, error) {
	d := &store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}
	if f.instance != nil {
		d.InstanceID = *f.instance
	}
	return d, nil
}

func (f rehearsalStoreFake) ListBackupHistory(context.Context, string, int, *time.Time) ([]store.BackupHistory, error) {
	return f.history, nil
}

type blockingSandbox struct{ destroyed atomic.Bool }

func (*blockingSandbox) Create(context.Context, upgraderehearsal.Copy) error { return nil }
func (*blockingSandbox) Restore(ctx context.Context, _ upgraderehearsal.Copy, _ store.BackupHistory) error {
	<-ctx.Done()
	return ctx.Err()
}
func (*blockingSandbox) Upgrade(context.Context, upgraderehearsal.Copy, string) error { return nil }
func (*blockingSandbox) Verify(context.Context, upgraderehearsal.Copy, string) error  { return nil }
func (s *blockingSandbox) Destroy(ctx context.Context, _ upgraderehearsal.Copy) error {
	s.destroyed.Store(ctx.Err() == nil)
	return nil
}

func newTestRehearsals(sandbox upgraderehearsal.Sandbox, instance *string) *UpgradeRehearsals {
	history := []store.BackupHistory{{ID: "b1", DatabaseName: "db", Status: store.BackupStatusSucceeded, SizeBytes: 10, FinishedAt: time.Now().Format(time.RFC3339)}}
	return &UpgradeRehearsals{
		Store:        rehearsalStoreFake{history: history, instance: instance},
		Drills:       &DrillRunner{},
		MaxBackupAge: func(context.Context) time.Duration { return time.Hour },
		Expansion:    func(context.Context) int { return 2 },
		sandbox:      func(string) upgraderehearsal.Sandbox { return sandbox },
		free:         func(string) (uint64, bool) { return 1 << 30, true },
	}
}

func startRehearsal(t *testing.T, u *UpgradeRehearsals) {
	t.Helper()
	res, err := u.Start(context.Background(), "db", "17")
	if err != nil || res.Status != upgraderehearsal.StatusRunning {
		t.Fatalf("start = %+v, %v", res, err)
	}
}

func finishedRehearsal(t *testing.T, u *UpgradeRehearsals) upgraderehearsal.Result {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		res, ok, err := u.Status(context.Background(), "db")
		if err != nil || !ok {
			t.Fatalf("status = %v, %v", ok, err)
		}
		if res.Status != upgraderehearsal.StatusRunning {
			return res
		}
		if time.Now().After(deadline) {
			t.Fatal("rehearsal did not stop")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestUpgradeRehearsalCancelDestroysCopy(t *testing.T) {
	sandbox := &blockingSandbox{}
	u := newTestRehearsals(sandbox, nil)
	startRehearsal(t, u)
	if ok, err := u.Cancel(context.Background(), "db"); !ok || err != nil {
		t.Fatalf("cancel = %v, %v", ok, err)
	}
	res := finishedRehearsal(t, u)
	if res.Status != upgraderehearsal.StatusFailed || !sandbox.destroyed.Load() {
		t.Fatalf("result = %+v, destroyed = %v", res, sandbox.destroyed.Load())
	}
}

type stickySandbox struct {
	blockingSandbox
	destroys atomic.Int32
}

func (*stickySandbox) Restore(context.Context, upgraderehearsal.Copy, store.BackupHistory) error {
	return nil
}

func (s *stickySandbox) Destroy(context.Context, upgraderehearsal.Copy) error {
	if s.destroys.Add(1) == 1 {
		return errors.New("daemon busy")
	}
	return nil
}

func TestUpgradeRehearsalRetriesFailedDestroyOnNextRun(t *testing.T) {
	sandbox := &stickySandbox{}
	u := newTestRehearsals(sandbox, nil)
	startRehearsal(t, u)
	if res := finishedRehearsal(t, u); res.CleanupError == "" {
		t.Fatalf("result = %+v, want a cleanup error", res)
	}
	startRehearsal(t, u)
	finishedRehearsal(t, u)
	// One failed, its retry, and the second run's own.
	if n := sandbox.destroys.Load(); n != 3 {
		t.Fatalf("destroys = %d, want 3", n)
	}
}

func TestUpgradeRehearsalResultNotInheritedByRecreatedDatabase(t *testing.T) {
	instance := "first"
	u := newTestRehearsals(&stickySandbox{}, &instance)
	startRehearsal(t, u)
	finishedRehearsal(t, u)
	instance = "second"
	if res, ok, err := u.Status(context.Background(), "db"); ok || err != nil {
		t.Fatalf("status = %+v, %v, %v, want none", res, ok, err)
	}
}

func TestUpgradeRehearsalDumpsSweptFromTempDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APP_DATA_DIR", "")
	t.Setenv("TMPDIR", tmp)
	f, err := os.CreateTemp(rehearsalDir(""), rehearsalDumpPattern)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	(&UpgradeRehearsals{}).SweepLeftovers()
	if _, err := os.Stat(f.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dump left behind: %v", err)
	}
}

func TestUpgradeRehearsalRetriesFailedDestroyOnSchedulerTick(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	sandbox := &stickySandbox{}
	u := newTestRehearsals(sandbox, nil)
	u.Drills = e.drill()
	startRehearsal(t, u)
	finishedRehearsal(t, u)
	s := &DrillScheduler{Store: e.hist, Secrets: newTestSecrets(), Runner: u.Drills, Prober: e.objs, Downloader: e.objs}
	// The second tick has nothing left to retry.
	for range 2 {
		if err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := sandbox.destroys.Load(); n != 2 {
		t.Fatalf("destroys = %d, want 2", n)
	}
}

type rootedRuntime struct{ docker.Runtime }

func (rootedRuntime) DockerRootDir(context.Context) (string, error) { return "/docker-root", nil }

func TestUpgradeRehearsalChecksDockerDataRootSpace(t *testing.T) {
	u := newTestRehearsals(&blockingSandbox{}, nil)
	u.Drills.Runtime = rootedRuntime{}
	u.free = func(dir string) (uint64, bool) {
		if dir == "/docker-root" {
			return 1, true
		}
		return 1 << 30, true
	}
	res, err := u.Start(context.Background(), "db", "17")
	if err != nil || res.Status != upgraderehearsal.StatusRefused {
		t.Fatalf("start = %+v, %v, want refused", res, err)
	}
}
