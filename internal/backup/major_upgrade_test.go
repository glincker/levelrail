package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type upgradeStoreFake struct {
	mu        sync.Mutex
	db        store.DesiredDatabase
	suspended bool
	upgrades  map[string]*store.MajorUpgrade
}

func newUpgradeStoreFake(version string) *upgradeStoreFake {
	return &upgradeStoreFake{db: store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: version}, upgrades: map[string]*store.MajorUpgrade{}}
}

func (s *upgradeStoreFake) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.db
	d.Suspended = s.suspended
	return &d, nil
}

func (s *upgradeStoreFake) SaveDesiredDatabase(_ context.Context, d store.DesiredDatabase) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.db = d
	return nil
}

func (s *upgradeStoreFake) UpdateDatabaseSuspended(_ context.Context, _ string, v bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.suspended = v
	return nil
}

func (s *upgradeStoreFake) StartMajorUpgrade(_ context.Context, u store.MajorUpgrade) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u.Status = store.BackupStatusRunning
	s.upgrades[u.ID] = &u
	return nil
}

func (s *upgradeStoreFake) ReopenMajorUpgradeForRollback(_ context.Context, u store.MajorUpgrade) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upgrades[u.ID].Status = store.BackupStatusRunning
	return nil
}

func (s *upgradeStoreFake) UpdateMajorUpgradePhase(_ context.Context, id, phase, snap string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.upgrades[id]
	u.Phase = phase
	if snap != "" {
		u.SnapshotVolume = snap
	}
	return nil
}

func (s *upgradeStoreFake) FinishMajorUpgrade(_ context.Context, id, status, msg, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.upgrades[id]
	u.Status, u.Error = status, msg
	switch status {
	case store.BackupStatusSucceeded:
		u.Phase = phaseHandover
	case store.MajorUpgradeStatusRolledBack:
		u.Phase = phaseRollbackHandover
	}
	return nil
}

func (s *upgradeStoreFake) GetMajorUpgrade(_ context.Context, id string) (store.MajorUpgrade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.upgrades[id]
	if !ok {
		return store.MajorUpgrade{}, store.ErrMajorUpgradeNotFound
	}
	return *u, nil
}

func (s *upgradeStoreFake) ListRunningMajorUpgrades(context.Context) ([]store.MajorUpgrade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.MajorUpgrade
	for _, u := range s.upgrades {
		if u.Status == store.BackupStatusRunning {
			out = append(out, *u)
		}
	}
	return out, nil
}

func (s *upgradeStoreFake) ClearMajorUpgradeSnapshot(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upgrades[id].SnapshotVolume = ""
	return nil
}

// upgradeRuntimeFake plays the reconciler too: db-main is gone while the
// database is suspended and runs the desired version otherwise.
type upgradeRuntimeFake struct {
	docker.Runtime
	st           *upgradeStoreFake
	mu           sync.Mutex
	ops          []string
	failExec     map[string]error
	oldCounts    string
	newCounts    string
	newVersion   string
	removedVols  []string
	missingImage string
	// emptySnapshot answers the volume check like a snapshot Docker recreated empty.
	emptySnapshot bool
}

func (r *upgradeRuntimeFake) record(op string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ops = append(r.ops, op)
}

func (r *upgradeRuntimeFake) opsJoined() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.ops, "\n")
}

func (r *upgradeRuntimeFake) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if name != "db-main" {
		return nil, nil
	}
	r.st.mu.Lock()
	defer r.st.mu.Unlock()
	if r.st.suspended {
		return nil, nil
	}
	return &docker.ContainerState{Running: true, Image: "postgres:" + r.st.db.Version}, nil
}

func (r *upgradeRuntimeFake) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	r.record("create " + spec.Name + " " + spec.Image)
	if r.missingImage != "" && spec.Image == r.missingImage {
		return "", errors.New("pull access denied: manifest unknown")
	}
	return spec.Name, nil
}
func (r *upgradeRuntimeFake) Start(context.Context, string) error { return nil }
func (r *upgradeRuntimeFake) Stop(_ context.Context, id string, _ time.Duration) error {
	r.record("stop " + id)
	return nil
}
func (r *upgradeRuntimeFake) Remove(_ context.Context, id string, _ bool) error {
	r.record("remove " + id)
	return nil
}
func (r *upgradeRuntimeFake) EnsureVolume(_ context.Context, name string) error {
	r.record("ensure-volume " + name)
	return nil
}
func (r *upgradeRuntimeFake) RemoveVolume(_ context.Context, name string) error {
	r.mu.Lock()
	r.removedVols = append(r.removedVols, name)
	r.mu.Unlock()
	return nil
}

func (r *upgradeRuntimeFake) Exec(_ context.Context, id string, cmd []string) (io.ReadCloser, error) {
	joined := strings.Join(cmd, " ")
	r.record("exec " + id + " " + joined)
	for sub, err := range r.failExec {
		if strings.Contains(joined, sub) {
			return nil, err
		}
	}
	out := ""
	if strings.Contains(joined, "echo files || echo empty") {
		out = "files"
		if r.emptySnapshot {
			out = "empty"
		}
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (r *upgradeRuntimeFake) ExecWithInput(_ context.Context, id string, _ []string, in io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(in)
	sql := string(b)
	out := ""
	switch {
	case strings.Contains(sql, "server_version_num"):
		out = r.newVersion
	case strings.Contains(sql, "string_agg"):
		out = r.oldCounts
		if id == "db-main" {
			out = r.newCounts
		}
	}
	return io.NopCloser(strings.NewReader(out + "\n")), nil
}

type upgradeDumper struct{ body string }

func (d upgradeDumper) Dump(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(d.body)), nil
}

type upgradeRestorer struct {
	err   error
	calls int
	got   string
}

func (r *upgradeRestorer) Restore(_ context.Context, _, _ string, dump io.Reader) error {
	r.calls++
	b, _ := io.ReadAll(dump)
	r.got = string(b)
	return r.err
}

const goodDump = "CREATE TABLE t (i int);\n-- PostgreSQL database dump complete\n"

func newUpgradeRunner(t *testing.T, st *upgradeStoreFake, rt *upgradeRuntimeFake, d Dumper, rs Restorer) *MajorUpgradeRunner {
	t.Helper()
	rt.st = st
	return &MajorUpgradeRunner{
		Store: st, Runtime: rt, Dumper: d, Restorer: rs,
		WorkDir: t.TempDir(), Wait: 2 * time.Second, Poll: time.Millisecond,
		Now: func() time.Time { return time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC) },
	}
}

func TestMajorUpgradeRunner_Success(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: "t=3", newVersion: "170002"}
	rs := &upgradeRestorer{}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{goodDump}, rs)

	if err := r.RunMajorUpgrade(context.Background(), "mu_abc1", "main", "17"); err != nil {
		t.Fatalf("RunMajorUpgrade() error = %v", err)
	}
	u := st.upgrades["mu_abc1"]
	if u.Status != store.BackupStatusSucceeded || u.Phase != phaseHandover {
		t.Errorf("upgrade = %+v, want succeeded after the handover", u)
	}
	if st.db.Version != "17" || st.suspended {
		t.Errorf("database version %q suspended %v, want 17 and running", st.db.Version, st.suspended)
	}
	if u.SnapshotVolume != "db-main-data-pre16-muabc1" {
		t.Errorf("snapshot volume = %q", u.SnapshotVolume)
	}
	if rs.got != goodDump {
		t.Errorf("restored dump = %q", rs.got)
	}
	ops := rt.opsJoined()
	for _, want := range []string{"create db-main-upgrade-src-muabc1 postgres:16", "cp -a /src/. /dst/", "rm -rf --"} {
		if !strings.Contains(ops, want) {
			t.Errorf("missing op %q in:\n%s", want, ops)
		}
	}
	if strings.Index(ops, "cp -a /src/. /dst/") > strings.Index(ops, "rm -rf --") {
		t.Error("the snapshot copy must happen before the live volume is wiped")
	}
}

func TestMajorUpgradeRunner_FailuresRollBack(t *testing.T) {
	tests := []struct {
		name       string
		newCounts  string
		newVersion string
		restoreErr error
	}{
		{"restore fails", "t=3", "170002", errors.New("psql: syntax error")},
		{"row counts differ", "t=2", "170002", nil},
		{"wrong server version", "t=3", "160004", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newUpgradeStoreFake("16")
			rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: tt.newCounts, newVersion: tt.newVersion}
			r := newUpgradeRunner(t, st, rt, upgradeDumper{goodDump}, &upgradeRestorer{err: tt.restoreErr})

			err := r.RunMajorUpgrade(context.Background(), "mu_x1", "main", "17")
			if err == nil || !strings.Contains(err.Error(), "rolled back to version 16") {
				t.Fatalf("RunMajorUpgrade() error = %v, want a rolled back failure", err)
			}
			u := st.upgrades["mu_x1"]
			if u.Status != store.MajorUpgradeStatusRolledBack {
				t.Errorf("status = %q, want rolled_back", u.Status)
			}
			if st.db.Version != "16" || st.suspended {
				t.Errorf("version %q suspended %v, want 16 and running", st.db.Version, st.suspended)
			}
			if got := strings.Count(rt.opsJoined(), "cp -a /src/. /dst/"); got != 2 {
				t.Errorf("volume copies = %d, want 2 (snapshot, then snapshot back)", got)
			}
			if len(rt.removedVols) != 0 {
				t.Errorf("snapshot must be kept after a rollback, removed %v", rt.removedVols)
			}
		})
	}
}

func TestMajorUpgradeRunner_FailureBeforeWipeLeavesDataUntouched(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: "t=3", newVersion: "170002"}
	rs := &upgradeRestorer{}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{"CREATE TABLE t (i int);\n"}, rs)

	err := r.RunMajorUpgrade(context.Background(), "mu_x2", "main", "17")
	if err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("error = %v, want a truncated dump failure", err)
	}
	u := st.upgrades["mu_x2"]
	if u.Status != store.BackupStatusFailed {
		t.Errorf("status = %q, want failed", u.Status)
	}
	if st.db.Version != "16" || st.suspended {
		t.Errorf("version %q suspended %v, want 16 and running", st.db.Version, st.suspended)
	}
	if strings.Contains(rt.opsJoined(), "rm -rf --") || rs.calls != 0 {
		t.Error("the live volume must not be wiped nor a restore attempted")
	}
	if len(rt.removedVols) != 1 || rt.removedVols[0] != "db-main-data-pre16-mux2" || u.SnapshotVolume != "" {
		t.Errorf("snapshot cleanup: removed %v, recorded %q", rt.removedVols, u.SnapshotVolume)
	}
}

func TestMajorUpgradeRunner_RollbackFailureNamesTheSnapshot(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: "t=3", newVersion: "170002"}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{goodDump}, &upgradeRestorer{err: errors.New("boom")})
	// The first copy (snapshot) succeeds; the second (copy back) fails.
	calls := 0
	rt.failExec = nil
	failing := &failSecondCopyRuntime{upgradeRuntimeFake: rt, calls: &calls}
	r.Runtime = failing

	err := r.RunMajorUpgrade(context.Background(), "mu_x3", "main", "17")
	if err == nil || !strings.Contains(err.Error(), "ROLLBACK FAILED") || !strings.Contains(err.Error(), "db-main-data-pre16-mux3") {
		t.Fatalf("error = %v, want ROLLBACK FAILED naming the snapshot volume", err)
	}
	// The live volume is empty now, so the attempt stays open and starts stay refused.
	if u := st.upgrades["mu_x3"]; u.Status != store.BackupStatusRunning || !strings.Contains(u.Error, "ROLLBACK FAILED") || !st.suspended {
		t.Errorf("upgrade = %+v suspended %v, want it open with the reason", u, st.suspended)
	}
	r.Runtime = rt
	r.RecoverInterrupted(context.Background())
	if u := st.upgrades["mu_x3"]; u.Status != store.MajorUpgradeStatusRolledBack || st.db.Version != "16" || st.suspended {
		t.Errorf("after a restart: upgrade %+v version %q suspended %v", u, st.db.Version, st.suspended)
	}
}

type failSecondCopyRuntime struct {
	*upgradeRuntimeFake
	calls *int
}

func (f *failSecondCopyRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if strings.Contains(strings.Join(cmd, " "), "cp -a") {
		*f.calls++
		if *f.calls == 2 {
			return nil, errors.New("disk full")
		}
	}
	return f.upgradeRuntimeFake.Exec(ctx, id, cmd)
}

func TestMajorUpgradeRunner_ManualRollbackAndDiscard(t *testing.T) {
	st := newUpgradeStoreFake("17")
	st.upgrades["mu_ok"] = &store.MajorUpgrade{ID: "mu_ok", DatabaseName: "main", FromVersion: "16", ToVersion: "17", Status: store.BackupStatusSucceeded, SnapshotVolume: "db-main-data-pre16-muok"}
	st.upgrades["mu_run"] = &store.MajorUpgrade{ID: "mu_run", Status: store.BackupStatusRunning, SnapshotVolume: "v"}
	st.upgrades["mu_none"] = &store.MajorUpgrade{ID: "mu_none", Status: store.BackupStatusSucceeded}
	rt := &upgradeRuntimeFake{}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{}, &upgradeRestorer{})

	if err := r.Rollback(context.Background(), "mu_run"); err == nil {
		t.Error("rolling back a running upgrade must be refused")
	}
	if err := r.Rollback(context.Background(), "mu_none"); err == nil {
		t.Error("rolling back an upgrade without a snapshot must be refused")
	}
	if err := r.Rollback(context.Background(), "mu_ok"); err != nil {
		t.Fatalf("Rollback() error = %v", err)
	}
	if st.db.Version != "16" || st.upgrades["mu_ok"].Status != store.MajorUpgradeStatusRolledBack {
		t.Errorf("version %q status %q, want 16 and rolled_back", st.db.Version, st.upgrades["mu_ok"].Status)
	}

	if err := r.DiscardSnapshot(context.Background(), "mu_run"); err == nil {
		t.Error("discarding a running upgrade's snapshot must be refused")
	}
	if err := r.DiscardSnapshot(context.Background(), "mu_ok"); err != nil {
		t.Fatalf("DiscardSnapshot() error = %v", err)
	}
	if len(rt.removedVols) != 1 || st.upgrades["mu_ok"].SnapshotVolume != "" {
		t.Errorf("removed %v, snapshot %q", rt.removedVols, st.upgrades["mu_ok"].SnapshotVolume)
	}
}

func TestMajorUpgradeRunner_RecoverInterrupted(t *testing.T) {
	t.Run("after the wipe rolls back", func(t *testing.T) {
		st := newUpgradeStoreFake("17")
		u := &store.MajorUpgrade{ID: "mu_r1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", Status: store.BackupStatusRunning, Phase: phaseRestore, SnapshotVolume: "snapvol"}
		st.upgrades[u.ID] = u
		rt := &upgradeRuntimeFake{}
		r := newUpgradeRunner(t, st, rt, upgradeDumper{}, &upgradeRestorer{})
		r.RecoverInterrupted(context.Background())
		if st.db.Version != "16" || st.upgrades["mu_r1"].Status != store.MajorUpgradeStatusRolledBack {
			t.Errorf("version %q status %q", st.db.Version, st.upgrades["mu_r1"].Status)
		}
	})
	t.Run("before the wipe unsuspends", func(t *testing.T) {
		st := newUpgradeStoreFake("16")
		st.suspended = true
		u := &store.MajorUpgrade{ID: "mu_r2", DatabaseName: "main", FromVersion: "16", ToVersion: "17", Status: store.BackupStatusRunning, Phase: phaseDump, SnapshotVolume: "snapvol"}
		st.upgrades[u.ID] = u
		rt := &upgradeRuntimeFake{}
		r := newUpgradeRunner(t, st, rt, upgradeDumper{}, &upgradeRestorer{})
		r.RecoverInterrupted(context.Background())
		if st.suspended || st.upgrades["mu_r2"].Status != store.BackupStatusFailed || len(rt.removedVols) != 1 {
			t.Errorf("suspended %v status %q removed %v", st.suspended, st.upgrades["mu_r2"].Status, rt.removedVols)
		}
	})
}

// startingDumper starts the database again while the snapshot is dumped, like a user or a script.
type startingDumper struct {
	upgradeDumper
	st *upgradeStoreFake
}

func (d startingDumper) Dump(ctx context.Context, engine, container string) (io.ReadCloser, error) {
	_ = d.st.UpdateDatabaseSuspended(ctx, "main", false)
	return d.upgradeDumper.Dump(ctx, engine, container)
}

func TestMajorUpgradeRunner_NeverWipesADatabaseStartedMeanwhile(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: "t=3", newVersion: "170002"}
	r := newUpgradeRunner(t, st, rt, startingDumper{upgradeDumper{goodDump}, st}, &upgradeRestorer{})
	err := r.RunMajorUpgrade(context.Background(), "mu_s1", "main", "17")
	if err == nil || !strings.Contains(err.Error(), "was started while") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(rt.opsJoined(), "rm -rf --") || st.db.Version != "16" || st.suspended {
		t.Errorf("version %q suspended %v ops:\n%s", st.db.Version, st.suspended, rt.opsJoined())
	}
}

func TestDumpIsComplete(t *testing.T) {
	tests := []struct {
		body    string
		wantErr bool
	}{
		{"x\n-- PostgreSQL database dump complete\n\n", false},
		{"", true},
		{"CREATE TABLE t(i int);\nCOPY t FROM stdin;\n", true},
	}
	for _, tt := range tests {
		f, err := os.CreateTemp(t.TempDir(), "d")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(tt.body)
		if err := dumpIsComplete(f); (err != nil) != tt.wantErr {
			t.Errorf("dumpIsComplete(%q) error = %v, wantErr %v", tt.body, err, tt.wantErr)
		}
		_ = f.Close()
	}
}

func TestMajorUpgradeRunner_MissingTargetImageFailsBeforeDowntime(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{missingImage: "postgres:99"}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{goodDump}, &upgradeRestorer{})

	err := r.RunMajorUpgrade(context.Background(), "mu_img", "main", "99")
	if err == nil || !strings.Contains(err.Error(), "postgres:99 is not available") {
		t.Fatalf("error = %v, want the missing image failure", err)
	}
	if st.upgrades["mu_img"].Status != store.BackupStatusFailed || st.suspended {
		t.Errorf("status %q suspended %v, want failed and never suspended", st.upgrades["mu_img"].Status, st.suspended)
	}
	if strings.Contains(rt.opsJoined(), "ensure-volume") {
		t.Error("no snapshot may be taken before the image check passes")
	}
}

// lockedPhaseStore fails phase writes, as a locked store would: the first n, or all when n is negative.
type lockedPhaseStore struct {
	*upgradeStoreFake
	phase    string
	failures int
}

func (s *lockedPhaseStore) UpdateMajorUpgradePhase(ctx context.Context, id, phase, snap string) error {
	if phase == s.phase && s.failures != 0 {
		s.failures--
		return errors.New("database is locked")
	}
	return s.upgradeStoreFake.UpdateMajorUpgradePhase(ctx, id, phase, snap)
}

func TestMajorUpgradeRunner_RollbackStopsTheDatabaseWhenThePhaseIsNotRecorded(t *testing.T) {
	for name, failures := range map[string]int{"recovers": 2, "never recovers": -1} {
		t.Run(name, func(t *testing.T) {
			st := newUpgradeStoreFake("17")
			st.upgrades["mu_l1"] = &store.MajorUpgrade{ID: "mu_l1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", Status: store.BackupStatusRunning, Phase: phaseVerify, SnapshotVolume: "snap"}
			rt := &upgradeRuntimeFake{}
			r := newUpgradeRunner(t, st, rt, upgradeDumper{}, &upgradeRestorer{})
			r.Wait = 50 * time.Millisecond
			r.Store = &lockedPhaseStore{upgradeStoreFake: st, phase: phaseRollback, failures: failures}
			r.RecoverInterrupted(context.Background())
			u, wiped := st.upgrades["mu_l1"], strings.Contains(rt.opsJoined(), "rm -rf --")
			if failures > 0 && (u.Status != store.MajorUpgradeStatusRolledBack || !wiped || st.db.Version != "16") {
				t.Errorf("upgrade %+v version %q", u, st.db.Version)
			}
			if failures < 0 && (u.Status != store.BackupStatusRunning || wiped || !st.suspended) {
				t.Errorf("upgrade %+v suspended %v wiped %v, want it stopped, open and untouched", u, st.suspended, wiped)
			}
		})
	}
}

func TestMajorUpgradeRunner_PostgresNeverRollsBackToAnEmptySnapshot(t *testing.T) {
	for _, status := range []string{store.BackupStatusSucceeded, store.BackupStatusRunning} {
		st := newUpgradeStoreFake("17")
		st.upgrades["mu_e1"] = &store.MajorUpgrade{ID: "mu_e1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", Status: status, Phase: phaseRollback, SnapshotVolume: "snap"}
		rt := &upgradeRuntimeFake{emptySnapshot: true}
		r := newUpgradeRunner(t, st, rt, upgradeDumper{}, &upgradeRestorer{})
		if status == store.BackupStatusRunning {
			r.RecoverInterrupted(context.Background())
		} else if err := r.Rollback(context.Background(), "mu_e1"); err == nil || st.suspended {
			t.Errorf("manual rollback: error %v suspended %v, want a refusal that leaves it running", err, st.suspended)
		}
		if strings.Contains(rt.opsJoined(), "rm -rf --") || st.db.Version != "17" {
			t.Errorf("%s: version %q ops:\n%s", status, st.db.Version, rt.opsJoined())
		}
	}
}

// Apps write to a finished Postgres upgrade, so the result is retried past the wait bound.
func TestMajorUpgradeRunner_KeepsRecordingAFinishedUpgrade(t *testing.T) {
	st := newUpgradeStoreFake("16")
	rt := &upgradeRuntimeFake{oldCounts: "t=3", newCounts: "t=3", newVersion: "170002"}
	r := newUpgradeRunner(t, st, rt, upgradeDumper{goodDump}, &upgradeRestorer{})
	r.Wait = 20 * time.Millisecond
	r.Store = &struct {
		*lockedPhaseStore
		finisher
	}{&lockedPhaseStore{upgradeStoreFake: st, phase: phaseHandover, failures: -1}, &flakyFinishStore{upgradeStoreFake: st, failures: 100}}
	if err := r.RunMajorUpgrade(context.Background(), "mu_k1", "main", "17"); err != nil {
		t.Fatal(err)
	}
	if u := st.upgrades["mu_k1"]; u.Status != store.BackupStatusSucceeded || u.Phase != phaseHandover {
		t.Errorf("upgrade = %+v", u)
	}
	wipes := strings.Count(rt.opsJoined(), "rm -rf --")
	r.RecoverInterrupted(context.Background())
	if st.db.Version != "17" || strings.Count(rt.opsJoined(), "rm -rf --") != wipes {
		t.Error("a restart rolled the finished upgrade back")
	}
}

type finisher interface {
	FinishMajorUpgrade(ctx context.Context, id, status, msg, at string) error
}

// restartingRuntimeFake always has a container that is down for the moment.
type restartingRuntimeFake struct{ *upgradeRuntimeFake }

func (restartingRuntimeFake) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: name}, nil
}

func TestMajorUpgradeWaitsForARestartingContainerToGo(t *testing.T) {
	r := &MajorUpgradeRunner{Runtime: restartingRuntimeFake{&upgradeRuntimeFake{}}, Wait: time.Nanosecond, Poll: time.Nanosecond}
	if err := r.waitContainerGone(context.Background(), "db-main"); err == nil {
		t.Fatal("a container that can still restart counted as gone")
	}
}

// parkedRuntimeFake only holds the container a replace has set aside.
type parkedRuntimeFake struct{ *upgradeRuntimeFake }

func (parkedRuntimeFake) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if name == "db-main.prev" {
		return &docker.ContainerState{ID: name}, nil
	}
	return nil, nil
}

func TestTeardownWaitsForAParkedContainerToGo(t *testing.T) {
	rt := parkedRuntimeFake{&upgradeRuntimeFake{}}
	upgrade := &MajorUpgradeRunner{Runtime: rt, Wait: time.Nanosecond, Poll: time.Nanosecond}
	if err := upgrade.waitContainerGone(context.Background(), "db-main"); err == nil {
		t.Error("major upgrade: a parked container counted as gone")
	}
	restore := &PITRRunner{Runtime: rt, TeardownTimeout: time.Nanosecond, PollInterval: time.Nanosecond}
	if err := restore.waitContainerGone(context.Background(), "db-main"); err == nil {
		t.Error("point-in-time restore: a parked container counted as gone")
	}
}
