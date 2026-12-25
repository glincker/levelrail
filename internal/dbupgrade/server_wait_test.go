package dbupgrade

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

func TestRunnerContinuesAfterTheServerComesBack(t *testing.T) {
	for _, step := range []string{"RunBackup", "CheckImage", "ImageDigest", "SnapshotData", "Health", "RemoveVolume"} {
		t.Run(step, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.rt.lost[step], fx.rt.offline = 1, 2
			fx.createRun(t, true)
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			got := fx.final(t)
			if got.State != store.DBUpgradeStateSucceeded || fx.store.version("main") != fakeTarget {
				t.Fatalf("state %q on %s (reason %q), want succeeded on %s", got.State, fx.store.version("main"), got.Reason, fakeTarget)
			}
			if fx.rt.called(step) < 2 {
				t.Errorf("%s was not repeated after the outage", step)
			}
			if fx.rt.called("SetVersion:"+fakeFrom) > 0 {
				t.Error("an outage reverted the database")
			}
			if _, waiting := got.Timings[TimingWaitingServer]; waiting {
				t.Error("a finished run still says it waits for its server")
			}
			if len(fx.rt.removedVolumes) != 1 {
				t.Errorf("removed volumes = %v, want the snapshot only", fx.rt.removedVolumes)
			}
		})
	}
}

func TestRunnerFinishesARevertCutOffByAnOutage(t *testing.T) {
	for step, path := range map[string]string{"RestoreSnapshot": RevertPathSnapshot, "ResetData": RevertPathBackup, "RestoreBackup": RevertPathBackup} {
		t.Run(step, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.rt.unhealthy[fakeTarget], fx.rt.writesNewFormat = true, true
			fx.rt.fail["RestoreSnapshot"] = path == RevertPathBackup
			fx.rt.lost[step], fx.rt.offline = 1, 2
			fx.createRun(t, true)
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			got := fx.final(t)
			if got.State != store.DBUpgradeStateReverted || got.RevertPath != path || fx.store.version("main") != fakeFrom {
				t.Fatalf("state %q path %q on %s (reason %q)", got.State, got.RevertPath, fx.store.version("main"), got.Reason)
			}
		})
	}
}

func TestRunnerGivesUpOnALostServerWithoutRemovingData(t *testing.T) {
	tests := []struct {
		step, wantState, wantVersion, wantReason string
	}{
		{"RunBackup", store.DBUpgradeStateFailed, fakeFrom, "nothing was changed"},
		{"SnapshotData", store.DBUpgradeStateFailed, fakeFrom, "version was not changed"},
		{"Health", store.DBUpgradeStateFailed, fakeTarget, "kept in volume db-main-data-preupgrade-test"},
		{"RemoveVolume", store.DBUpgradeStateSucceeded, fakeTarget, "still on it"},
	}
	for _, tt := range tests {
		t.Run(tt.step, func(t *testing.T) {
			fx := newRunnerFixture(t, store.EnginePostgres)
			fx.runner.ServerWait, fx.runner.ServerGiveUp = 5*time.Millisecond, 5*time.Millisecond
			fx.rt.lost[tt.step], fx.rt.offline = 1, -1
			fx.createRun(t, true)
			if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
				t.Fatal(err)
			}
			got := fx.final(t)
			if got.State != tt.wantState || fx.store.version("main") != tt.wantVersion || !strings.Contains(got.Reason, tt.wantReason) {
				t.Fatalf("state %q on %s, reason %q", got.State, fx.store.version("main"), got.Reason)
			}
			if fx.rt.suspended {
				t.Error("the database was left stopped")
			}
			if len(fx.rt.removedVolumes) > 0 || fx.rt.called("RestoreSnapshot")+fx.rt.called("ResetData") > 0 {
				t.Errorf("data was touched while the server was away: %v", fx.rt.calls)
			}
		})
	}
}

func TestRunnerStartsTheOldVersionAfterALongOutageInTheSnapshot(t *testing.T) {
	fx := newRunnerFixture(t, store.EnginePostgres)
	fx.runner.ServerWait = time.Nanosecond
	fx.rt.lost["SnapshotData"], fx.rt.offline = 1, 1
	fx.createRun(t, true)
	if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
		t.Fatal(err)
	}
	got := fx.final(t)
	if got.State != store.DBUpgradeStateFailed || fx.store.version("main") != fakeFrom || fx.rt.suspended {
		t.Fatalf("state %q on %s, stopped %v (reason %q)", got.State, fx.store.version("main"), fx.rt.suspended, got.Reason)
	}
}

func TestRunnerRestartWhileWaitingKeepsTheOutageStart(t *testing.T) {
	fx := newRunnerFixture(t, store.EnginePostgres)
	fx.createRun(t, true)
	run := fx.final(t)
	run.State, run.Phase = store.DBUpgradeStateVerifying, PhaseHealth
	run.SnapshotVolume = "snap"
	run.Timings = map[string]string{TimingWaitingServer: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)}
	if err := fx.store.UpdateDBUpgradeRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	fx.runner.ServerGiveUp = 30 * time.Minute
	fx.rt.lost["Health"], fx.rt.offline = 1, -1
	if err := fx.runner.Drive(context.Background(), "dbu_test"); err != nil {
		t.Fatal(err)
	}
	if got := fx.final(t); got.State != store.DBUpgradeStateFailed || !strings.Contains(got.Reason, "did not reconnect") {
		t.Fatalf("state %q reason %q, want the hour before the restart to count", got.State, got.Reason)
	}
}

func TestManagerRefusesADatabaseOnALostServer(t *testing.T) {
	now := time.Date(2026, 10, 10, 3, 15, 0, 0, time.UTC)
	m, s := newTestManager(t, now, store.DesiredDatabase{Name: "cache", Engine: "redis", Version: "7.2.10", BackupTargetID: "tgt", NodeID: "n2"})
	s.policies["cache"] = windowPolicy("cache", store.DBAutoUpgradePatch)
	why := "server not connected: n2"
	m.Unreachable = func(context.Context, store.DesiredDatabase) string { return why }
	ctx := context.Background()
	if err := m.Tick(ctx); err != nil || len(s.runs) != 0 {
		t.Fatalf("Tick() = %v with %d runs, want none", err, len(s.runs))
	}
	if _, err := m.UpgradeNow(ctx, "cache", "7.2.11", "admin"); !errors.Is(err, ErrConflict) {
		t.Fatalf("UpgradeNow() error = %v, want ErrConflict", err)
	}
	if ov, err := m.Overview(ctx, "cache"); err != nil || !slices.Contains(ov.Blockers, why) {
		t.Fatalf("Overview() blockers = %v, %v", ov.Blockers, err)
	}
	why = ""
	if err := m.Tick(ctx); err != nil || len(s.runs) != 1 {
		t.Fatalf("Tick() after the reconnect = %v with %d runs, want one", err, len(s.runs))
	}
	for _, run := range s.runs {
		if run.NodeID != "n2" {
			t.Errorf("run server = %q, want n2", run.NodeID)
		}
	}
}

type fakeDockerStore struct {
	DockerStore
	db store.DesiredDatabase
}

func (s *fakeDockerStore) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	d := s.db
	return &d, nil
}

func (s *fakeDockerStore) UpdateDatabaseSuspended(_ context.Context, _ string, v bool) error {
	s.db.Suspended = v
	return nil
}

func (s *fakeDockerStore) SaveDesiredDatabase(_ context.Context, d store.DesiredDatabase) error {
	s.db = d
	return nil
}

// fakeServer is one agent session. containers are running containers by name.
type fakeServer struct {
	VolumeRuntime
	containers map[string]bool
	inspectErr error
	ops        []string
}

func (f *fakeServer) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if f.inspectErr != nil {
		return nil, f.inspectErr
	}
	if !f.containers[name] {
		return nil, nil
	}
	return &docker.ContainerState{ID: name, Name: name, Running: true}, nil
}

func (f *fakeServer) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.ops = append(f.ops, "create "+spec.Name)
	return spec.Name, nil
}

func (f *fakeServer) Remove(_ context.Context, id string, _ bool) error {
	f.ops = append(f.ops, "remove "+id)
	delete(f.containers, id)
	return nil
}

func (f *fakeServer) EnsureVolume(context.Context, string) error { return nil }

func remoteFixture(session *fakeServer) (*DockerRuntime, *fakeServer, func(*fakeServer)) {
	local := &fakeServer{}
	rt := &DockerRuntime{
		Store:  &fakeDockerStore{db: store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: fakeFrom, NodeID: "n2"}},
		Docker: local, StopWait: time.Millisecond,
		Server: func(string) (VolumeRuntime, bool, error) {
			if session == nil {
				return nil, true, errors.New("not registered")
			}
			return session, true, nil
		},
		CopyVolume:     func(context.Context, docker.Runtime, string, string) error { return nil },
		WipeVolume:     func(context.Context, docker.Runtime, string) error { return nil },
		VolumeHasFiles: func(context.Context, docker.Runtime, string) (bool, error) { return true, nil },
	}
	return rt, local, func(next *fakeServer) { session = next }
}

func TestDockerRuntimeTellsALostServerFromAFailedStep(t *testing.T) {
	copyFailed := errors.New("no space left on device")
	tests := []struct {
		name     string
		during   func(s *fakeServer, reconnect func(*fakeServer))
		wantLost bool
	}{
		{"the step itself failed", func(*fakeServer, func(*fakeServer)) {}, false},
		{"the session ended", func(_ *fakeServer, reconnect func(*fakeServer)) { reconnect(nil) }, true},
		{"the agent reconnected meanwhile", func(_ *fakeServer, reconnect func(*fakeServer)) { reconnect(&fakeServer{}) }, true},
		{"the server stopped answering", func(s *fakeServer, _ func(*fakeServer)) { s.inspectErr = docker.ErrNodeSlow }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := &fakeServer{}
			rt, local, reconnect := remoteFixture(session)
			rt.CopyVolume = func(context.Context, docker.Runtime, string, string) error {
				tt.during(session, reconnect)
				return copyFailed
			}
			err := rt.SnapshotData(context.Background(), "main", "snap")
			if !errors.Is(err, copyFailed) || errors.Is(err, ErrServerLost) != tt.wantLost {
				t.Fatalf("SnapshotData() error = %v, want lost %v", err, tt.wantLost)
			}
			if len(local.ops) > 0 {
				t.Errorf("the control plane's own Docker was used: %v", local.ops)
			}
		})
	}
	rt, _, _ := remoteFixture(nil)
	if err := rt.Reachable(context.Background(), "main"); !errors.Is(err, ErrServerLost) {
		t.Errorf("Reachable() on an offline server = %v, want ErrServerLost", err)
	}
}

func TestDockerRuntimeNeverWipesDataForAnEmptySnapshot(t *testing.T) {
	rt, _, _ := remoteFixture(&fakeServer{})
	wiped := false
	rt.WipeVolume = func(context.Context, docker.Runtime, string) error { wiped = true; return nil }
	rt.VolumeHasFiles = func(context.Context, docker.Runtime, string) (bool, error) { return false, nil }
	if err := rt.RestoreSnapshot(context.Background(), "main", "snap", fakeFrom); err == nil || errors.Is(err, ErrServerLost) {
		t.Fatalf("RestoreSnapshot() error = %v, want a refusal", err)
	}
	if wiped {
		t.Fatal("the data volume was wiped although the snapshot is empty")
	}
}

func TestDockerRuntimeRemovesALeftoverHelperFirst(t *testing.T) {
	session := &fakeServer{containers: map[string]bool{helperName("main"): true}}
	rt, _, _ := remoteFixture(session)
	if err := rt.CheckImage(context.Background(), "main", store.EnginePostgres, fakeTarget); err != nil {
		t.Fatal(err)
	}
	want := "remove dbupgrade-helper-main,create dbupgrade-helper-main,remove dbupgrade-helper-main"
	if got := strings.Join(session.ops, ","); got != want {
		t.Fatalf("operations = %q, want %q", got, want)
	}
	if database.ContainerName("main") == helperName("main") {
		t.Fatal("the helper shares the database container's name")
	}
}
