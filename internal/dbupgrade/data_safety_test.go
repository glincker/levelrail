package dbupgrade

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// restartingServer always has a container that is down for the moment.
type restartingServer struct{ *fakeServer }

func (restartingServer) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: name, Name: name}, nil
}

// parkedServer holds only the old container, parked by a replace that can still bring it back.
type parkedServer struct{ *fakeServer }

func (parkedServer) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if !strings.HasSuffix(name, ".prev") {
		return nil, nil
	}
	return &docker.ContainerState{ID: name, Name: name}, nil
}

func TestDockerRuntimeDoesNotCopyUnderAContainerThatCanReturn(t *testing.T) {
	for name, server := range map[string]VolumeRuntime{
		"restarting": restartingServer{&fakeServer{}},
		"parked":     parkedServer{&fakeServer{}},
	} {
		t.Run(name, func(t *testing.T) {
			rt, _, _ := remoteFixture(nil)
			rt.StopWait = time.Nanosecond
			rt.Server = func(string) (VolumeRuntime, bool, error) { return server, true, nil }
			touched := false
			rt.WipeVolume = func(context.Context, docker.Runtime, string) error { touched = true; return nil }
			rt.CopyVolume = func(context.Context, docker.Runtime, string, string) error { touched = true; return nil }
			if err := rt.SnapshotData(context.Background(), "main", "snap"); err == nil || !strings.Contains(err.Error(), "not stopped") {
				t.Errorf("SnapshotData() error = %v, want the container to count as not stopped", err)
			}
			if touched {
				t.Error("a volume was touched while the container could still return")
			}
		})
	}
}

func TestRunnerStopsWhenTheDatabaseMoved(t *testing.T) {
	tests := []struct {
		state, phase, wantState, wantReason string
	}{
		{store.DBUpgradeStateBackingUp, PhaseBackup, store.DBUpgradeStateFailed, "nothing was changed"},
		{store.DBUpgradeStateUpgrading, PhaseBump, store.DBUpgradeStateFailed, "volume snap"},
		{store.DBUpgradeStateVerifying, PhaseRevertBackup, store.DBUpgradeStateFailed, "volume snap"},
		{store.DBUpgradeStateVerifying, PhaseCleanup, store.DBUpgradeStateSucceeded, "volume snap"},
	}
	for _, tt := range tests {
		t.Run(tt.phase, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.createRun(t, true)
			run := fx.final(t)
			run.State, run.Phase, run.SnapshotVolume, run.NodeID = tt.state, tt.phase, "snap", "n1"
			if err := fx.store.UpdateDBUpgradeRun(context.Background(), run); err != nil {
				t.Fatal(err)
			}
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			got := fx.final(t)
			if got.State != tt.wantState || !strings.Contains(got.Reason, "moved") || !strings.Contains(got.Reason, tt.wantReason) {
				t.Fatalf("state %q reason %q", got.State, got.Reason)
			}
			if len(fx.rt.calls) > 0 {
				t.Errorf("the run still acted on the database: %v", fx.rt.calls)
			}
		})
	}
}

// lateBackupDamage passes the verification before the upgrade and fails every later one.
type lateBackupDamage struct{ *fakeRuntime }

func (f lateBackupDamage) VerifyStatus(ctx context.Context, backupID, vid string) (string, error) {
	if f.called("RunVerify") > 1 {
		return store.BackupVerificationStatusFailed, nil
	}
	return f.fakeRuntime.VerifyStatus(ctx, backupID, vid)
}

func TestRunnerNeverEmptiesTheVolumeForABadBackup(t *testing.T) {
	fx := newRunnerFixture(t, store.EnginePostgres)
	fx.rt.unhealthy[fakeTarget], fx.rt.writesNewFormat, fx.rt.fail["RestoreSnapshot"] = true, true, true
	fx.runner.Runtime = lateBackupDamage{fx.rt}
	fx.createRun(t, true)
	if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
		t.Fatal(err)
	}
	got := fx.final(t)
	if got.State != store.DBUpgradeStateFailed || !strings.Contains(got.Reason, "was not emptied") || !strings.Contains(got.Reason, "kept in volume") {
		t.Errorf("state %q reason %q", got.State, got.Reason)
	}
	if fx.rt.called("ResetData") > 0 || len(fx.rt.removedVolumes) > 0 {
		t.Errorf("data was removed: %v", fx.rt.calls)
	}
}

// snapshotErrors makes the first RestoreSnapshot calls fail with errs, in order.
type snapshotErrors struct {
	*fakeRuntime
	errs []error
}

func (f *snapshotErrors) RestoreSnapshot(ctx context.Context, name, volume, version string) error {
	if len(f.errs) == 0 {
		return f.fakeRuntime.RestoreSnapshot(ctx, name, volume, version)
	}
	err := f.errs[0]
	f.errs = f.errs[1:]
	return err
}

func TestRunnerRetriesTheSnapshotBeforeTheBackup(t *testing.T) {
	tests := []struct {
		name     string
		errs     []error
		wantPath string
	}{
		{"passing failures", []error{errInjected, errInjected}, RevertPathSnapshot},
		{"empty snapshot", []error{ErrSnapshotEmpty}, RevertPathBackup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.runner.HealthTimeout = 200 * time.Millisecond
			fx.rt.unhealthy[fakeTarget], fx.rt.writesNewFormat = true, true
			fx.runner.Runtime = &snapshotErrors{fakeRuntime: fx.rt, errs: tt.errs}
			fx.createRun(t, true)
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			got := fx.final(t)
			if got.State != store.DBUpgradeStateReverted || got.RevertPath != tt.wantPath {
				t.Fatalf("state %q path %q reason %q", got.State, got.RevertPath, got.Reason)
			}
			kept := !slices.Contains(fx.rt.removedVolumes, got.SnapshotVolume)
			if named := strings.Contains(got.Reason, got.SnapshotVolume+" is kept"); named != kept {
				t.Errorf("snapshot kept %v, but reason = %q", kept, got.Reason)
			}
		})
	}
}

func TestRunnerNamesASnapshotItCouldNotRemove(t *testing.T) {
	fx := newRunnerFixture(t, store.EngineMariaDB)
	fx.rt.unhealthy[fakeTarget], fx.rt.fail["RemoveVolume"] = true, true
	fx.createRun(t, true)
	if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
		t.Fatal(err)
	}
	got := fx.final(t)
	if got.State != store.DBUpgradeStateReverted || !strings.Contains(got.Reason, "health check") || !strings.Contains(got.Reason, got.SnapshotVolume+" is kept") {
		t.Fatalf("state %q reason %q", got.State, got.Reason)
	}
}

// deepCheckFails runs the right image but does not answer a query.
type deepCheckFails struct{ *fakeRuntime }

func (f deepCheckFails) Health(ctx context.Context, db store.DesiredDatabase, version string, deep bool) (bool, string, error) {
	if deep {
		return false, "", errors.New("connection refused")
	}
	return f.fakeRuntime.Health(ctx, db, version, deep)
}

func TestRunnerKeepsTheSnapshotOfAnUnverifiedUpgrade(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		fx := newRunnerFixture(t, store.EnginePostgres)
		if !healthy {
			fx.runner.Runtime = deepCheckFails{fx.rt}
		}
		fx.createRun(t, true)
		run := fx.final(t)
		run.VerifyAfter = false
		if err := fx.store.UpdateDBUpgradeRun(context.Background(), run); err != nil {
			t.Fatal(err)
		}
		if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
			t.Fatal(err)
		}
		got := fx.final(t)
		if got.State != store.DBUpgradeStateSucceeded || (len(fx.rt.removedVolumes) == 1) != healthy {
			t.Errorf("healthy %v: state %q, removed %v", healthy, got.State, fx.rt.removedVolumes)
		}
		if named := strings.Contains(got.Reason, got.SnapshotVolume+" is kept"); named == healthy {
			t.Errorf("healthy %v: reason = %q", healthy, got.Reason)
		}
	}
}

func TestRunnerGivesServersTimeToReconnectAfterARestart(t *testing.T) {
	tests := []struct{ state, phase, lost, version string }{
		{store.DBUpgradeStateUpgrading, PhasePreflight, "CheckImage", fakeFrom},
		{store.DBUpgradeStateVerifying, PhaseHealth, "Health", fakeTarget},
	}
	for _, tt := range tests {
		t.Run(tt.phase, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.runner.Started, fx.runner.ServerWait, fx.runner.ServerGiveUp = time.Now(), time.Minute, time.Minute
			fx.rt.lost[tt.lost], fx.rt.offline = 1, 3
			fx.store.setVersion("main", tt.version)
			fx.createRun(t, true)
			run := fx.final(t)
			run.State, run.Phase = tt.state, tt.phase
			run.Timings = map[string]string{TimingWaitingServer: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
			if err := fx.store.UpdateDBUpgradeRun(context.Background(), run); err != nil {
				t.Fatal(err)
			}
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			if got := fx.final(t); got.State != store.DBUpgradeStateSucceeded {
				t.Fatalf("state %q reason %q, want the run to continue", got.State, got.Reason)
			}
		})
	}
}
