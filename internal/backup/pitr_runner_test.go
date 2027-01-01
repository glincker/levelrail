package backup

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// fakePITRHistoryStore backs PITRHistoryStore for pitr_runner_test.go.
// suspendCalls records every UpdateDatabaseSuspended call in order, so
// tests can assert the destructive phase actually bracketed itself with
// suspend-true then suspend-false.
type fakePITRHistoryStore struct {
	baseBackups map[string]store.BaseBackupHistory
	targets     map[string]store.BackupTarget
	oldest      store.BaseBackupHistory
	hasOldest   bool

	started  []store.PITRRestoreHistory
	finished []struct {
		id, status, errMsg, finishedAt string
	}
	suspendCalls []bool

	getBaseBackupErr error
	suspendErr       error
	// marks records the hold and fork writes in order, markErr fails the named one.
	marks    []string
	markErr  map[string]error
	restores []store.PITRRestoreHistory
}

func (f *fakePITRHistoryStore) GetOldestSucceededBaseBackup(_ context.Context, _ string) (store.BaseBackupHistory, bool, error) {
	return f.oldest, f.hasOldest, nil
}

func (f *fakePITRHistoryStore) GetBackupTarget(_ context.Context, id string) (store.BackupTarget, error) {
	t, ok := f.targets[id]
	if !ok {
		return store.BackupTarget{}, store.ErrBackupTargetNotFound
	}
	return t, nil
}

func (f *fakePITRHistoryStore) GetBaseBackupHistory(_ context.Context, id string) (store.BaseBackupHistory, error) {
	if f.getBaseBackupErr != nil {
		return store.BaseBackupHistory{}, f.getBaseBackupErr
	}
	b, ok := f.baseBackups[id]
	if !ok {
		return store.BaseBackupHistory{}, store.ErrBaseBackupHistoryNotFound
	}
	return b, nil
}

func (f *fakePITRHistoryStore) StartPITRRestoreHistory(_ context.Context, h store.PITRRestoreHistory) error {
	f.started = append(f.started, h)
	return nil
}

func (f *fakePITRHistoryStore) FinishPITRRestoreHistory(_ context.Context, id, status, errMsg, finishedAt string) error {
	f.finished = append(f.finished, struct {
		id, status, errMsg, finishedAt string
	}{id, status, errMsg, finishedAt})
	return nil
}

func (f *fakePITRHistoryStore) UpdateDatabaseSuspended(_ context.Context, _ string, suspended bool) error {
	if f.suspendErr != nil {
		return f.suspendErr
	}
	f.suspendCalls = append(f.suspendCalls, suspended)
	return nil
}

func (f *fakePITRHistoryStore) mark(name string) error {
	if err := f.markErr[name]; err != nil {
		return err
	}
	f.marks = append(f.marks, name)
	return nil
}

func (f *fakePITRHistoryStore) HoldPITRRestore(context.Context, string, string, string) error {
	return f.mark("hold")
}

func (f *fakePITRHistoryStore) OpenPITRFork(ctx context.Context, _, name, _ string) error {
	return errors.Join(f.mark("open"), f.UpdateDatabaseSuspended(ctx, name, false))
}

func (f *fakePITRHistoryStore) UndoPITRFork(ctx context.Context, _, name, _ string) error {
	return errors.Join(f.mark("undo"), f.UpdateDatabaseSuspended(ctx, name, true))
}

func (f *fakePITRHistoryStore) SettlePITRRestore(context.Context, string, string) error {
	return f.mark("settle")
}

func (f *fakePITRHistoryStore) ListPITRRestoreHistory(_ context.Context, _ string) ([]store.PITRRestoreHistory, error) {
	return f.restores, nil
}

// fakePITRRestorer records the arguments Restore was called with rather
// than doing anything real to a volume.
type fakePITRRestorer struct {
	gotVolume string
	gotBody   string
	gotTime   time.Time
	err       error
}

func (f *fakePITRRestorer) Restore(_ context.Context, dataVolumeName string, baseBackup io.Reader, targetTime time.Time, _ string) error {
	f.gotVolume = dataVolumeName
	b, _ := io.ReadAll(baseBackup)
	f.gotBody = string(b)
	f.gotTime = targetTime
	return f.err
}

// fakePITRRuntime is a minimal docker.Runtime standing in for the
// container-lifecycle side of a restore: InspectByName reports "gone"
// until goneAfter calls, then "running" from then on; Exec answers the
// promotion probe with recoveringFor calls of "t" before switching to
// "f", the same "eventually converges" shape a real container's own
// recovery-then-promote sequence has.
type fakePITRRuntime struct {
	inspectCalls int
	goneAfter    int // InspectByName returns nil (gone) for calls <= goneAfter
	inspectErr   error

	execCalls     int
	recoveringFor int // Exec (the promotion probe) answers "t" for calls <= recoveringFor
}

func (f *fakePITRRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if strings.HasSuffix(name, ".prev") {
		return nil, nil
	}
	f.inspectCalls++
	if f.inspectErr != nil {
		return nil, f.inspectErr
	}
	if f.inspectCalls <= f.goneAfter {
		return nil, nil
	}
	return &docker.ContainerState{ID: "c1", Name: name, Running: true}, nil
}

func (f *fakePITRRuntime) Exec(_ context.Context, _ string, _ []string) (io.ReadCloser, error) {
	f.execCalls++
	if f.execCalls <= f.recoveringFor {
		return io.NopCloser(strings.NewReader("t")), nil
	}
	return io.NopCloser(strings.NewReader("f")), nil
}

func (f *fakePITRRuntime) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}
func (f *fakePITRRuntime) Create(context.Context, docker.ContainerSpec) (string, error) {
	return "", nil
}
func (f *fakePITRRuntime) Start(context.Context, string) error { return nil }
func (f *fakePITRRuntime) Events(context.Context) (<-chan docker.Event, <-chan error) {
	return nil, nil
}
func (f *fakePITRRuntime) ListImages(context.Context, string) ([]docker.ImageInfo, error) {
	return nil, nil
}
func (f *fakePITRRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return nil, nil
}
func (f *fakePITRRuntime) Stop(context.Context, string, time.Duration) error { return nil }
func (f *fakePITRRuntime) Remove(context.Context, string, bool) error        { return nil }
func (f *fakePITRRuntime) UpdateResources(context.Context, string, docker.Resources) error {
	return nil
}
func (f *fakePITRRuntime) EnsureVolume(context.Context, string) error { return nil }
func (f *fakePITRRuntime) EnsureNetwork(context.Context, string) (string, error) {
	return "", nil
}
func (f *fakePITRRuntime) RemoveNetwork(context.Context, string) error          { return nil }
func (f *fakePITRRuntime) NetworkConnect(context.Context, string, string) error { return nil }
func (f *fakePITRRuntime) NetworkDisconnect(context.Context, string, string, bool) error {
	return nil
}
func (f *fakePITRRuntime) ListNetworksByPrefix(context.Context, string) ([]docker.NetworkInfo, error) {
	return nil, nil
}

func newTestPITRRunner(st *fakePITRHistoryStore, restorer *fakePITRRestorer, rt *fakePITRRuntime, downloaderErr error) *PITRRunner {
	return &PITRRunner{
		Store:           st,
		Secrets:         stubSecrets{},
		Downloader:      &fakeDownloader{content: "base-tar-bytes", err: downloaderErr},
		Restorer:        restorer,
		Runtime:         rt,
		Now:             func() time.Time { return time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC) },
		PollInterval:    time.Millisecond,
		TeardownTimeout: 200 * time.Millisecond,
		StartupTimeout:  200 * time.Millisecond,
		PromoteTimeout:  200 * time.Millisecond,
	}
}

func TestPITRRunner_RunPITRRestore_UnreachableTimelineTouchesNothing(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusSucceeded, StartedAt: "2026-08-14T01:00:00Z"},
		},
		restores: []store.PITRRestoreHistory{
			{Status: store.BackupStatusSucceeded, FinishedAt: "2026-08-14T02:00:00Z"},
			{Status: store.BackupStatusSucceeded, FinishedAt: "2026-08-14T08:00:00Z"},
		},
	}
	restorer := &fakePITRRestorer{}
	r := newTestPITRRunner(st, restorer, &fakePITRRuntime{}, nil)

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Date(2026, 8, 14, 6, 0, 0, 0, time.UTC))
	if err == nil || !strings.Contains(err.Error(), "cannot reach") {
		t.Fatalf("RunPITRRestore() error = %v, want a timeline refusal", err)
	}
	if restorer.gotVolume != "" || len(st.suspendCalls) != 0 {
		t.Errorf("restore touched the database: volume %q, suspends %v", restorer.gotVolume, st.suspendCalls)
	}
}

func TestPITRRunner_RunPITRRestore_Success(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", ObjectKey: "mydb/base-1.tar", Status: store.BackupStatusSucceeded},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1", Provider: store.BackupProviderCustom}},
	}
	restorer := &fakePITRRestorer{}
	rt := &fakePITRRuntime{goneAfter: 1, recoveringFor: 2}
	r := newTestPITRRunner(st, restorer, rt, nil)

	target := time.Date(2026, 8, 14, 6, 0, 0, 0, time.UTC)
	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", target)
	if err != nil {
		t.Fatalf("RunPITRRestore() error = %v", err)
	}

	if restorer.gotVolume != "db-mydb-data" || restorer.gotBody != "base-tar-bytes" || !restorer.gotTime.Equal(target) {
		t.Errorf("Restore called with (%q, %q, %v), want (db-mydb-data, base-tar-bytes, %v)", restorer.gotVolume, restorer.gotBody, restorer.gotTime, target)
	}
	if len(st.suspendCalls) < 2 || st.suspendCalls[0] != true || st.suspendCalls[len(st.suspendCalls)-1] != false {
		t.Fatalf("suspendCalls = %v, want starting true, ending false", st.suspendCalls)
	}
	if len(st.finished) != 1 || st.finished[0].status != store.BackupStatusSucceeded {
		t.Fatalf("finished = %+v, want one succeeded row", st.finished)
	}
	if len(st.started) != 1 || st.started[0].BaseBackupHistoryID != "bbh_1" {
		t.Fatalf("started = %+v", st.started)
	}
}

func TestPITRRunner_RunPITRRestore_BaseBackupNotSucceeded_NeverSuspends(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusFailed},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
	}
	restorer := &fakePITRRestorer{}
	rt := &fakePITRRuntime{}
	r := newTestPITRRunner(st, restorer, rt, nil)

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil {
		t.Fatal("RunPITRRestore() error = nil, want a refusal to restore from a non-succeeded base backup")
	}
	if len(st.suspendCalls) != 0 {
		t.Errorf("suspendCalls = %v, want none: a failed base backup must never touch the live container", st.suspendCalls)
	}
	if len(st.finished) != 1 || st.finished[0].status != store.BackupStatusFailed {
		t.Fatalf("finished = %+v, want one failed row", st.finished)
	}
}

func TestPITRRunner_RunPITRRestore_DownloadFails_NeverSuspends(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusSucceeded},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
	}
	restorer := &fakePITRRestorer{}
	rt := &fakePITRRuntime{}
	r := newTestPITRRunner(st, restorer, rt, errors.New("network unreachable"))

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil {
		t.Fatal("RunPITRRestore() error = nil, want the download failure")
	}
	if len(st.suspendCalls) != 0 {
		t.Errorf("suspendCalls = %v, want none: a download failure never touches the live container", st.suspendCalls)
	}
}

func TestPITRRunner_RunPITRRestore_RestoreFails_StillUnsuspends(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusSucceeded},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
	}
	restorer := &fakePITRRestorer{err: errors.New("volume extract failed: disk full")}
	rt := &fakePITRRuntime{goneAfter: 100}
	r := newTestPITRRunner(st, restorer, rt, nil)

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil {
		t.Fatal("RunPITRRestore() error = nil, want the restore failure")
	}
	if !strings.Contains(err.Error(), "was put back") || !slices.Equal(st.suspendCalls, []bool{true, true, false}) {
		t.Fatalf("suspendCalls = %v, err = %v, want [true, true, false] and the data put back: a failed restore must still leave the database unsuspended", st.suspendCalls, err)
	}
	if len(st.finished) != 1 || st.finished[0].status != store.BackupStatusFailed {
		t.Fatalf("finished = %+v, want one failed row", st.finished)
	}
}

func TestPITRRunner_RunPITRRestore_NeverPromotes_TimesOutAsFailure(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusSucceeded},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
	}
	restorer := &fakePITRRestorer{}
	// recoveringFor is huge: the promotion probe always answers "t"
	// (still recovering), simulating a target timestamp that can never be
	// reached because the archived WAL ran out first.
	rt := &fakePITRRuntime{goneAfter: 1, recoveringFor: 1_000_000}
	r := newTestPITRRunner(st, restorer, rt, nil)

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil {
		t.Fatal("RunPITRRestore() error = nil, want a timeout: recovery that never promotes must be reported as a failure, never silently treated as success")
	}
	if len(st.finished) != 1 || st.finished[0].status != store.BackupStatusFailed {
		t.Fatalf("finished = %+v, want one failed row", st.finished)
	}
}

func TestPITRRunner_RunPITRRestore_BaseBackupOfAnotherDatabase_NeverSuspends(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{
			"bbh_1": {ID: "bbh_1", DatabaseName: "other", TargetID: "tgt_1", Status: store.BackupStatusSucceeded},
		},
		targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
	}
	restorer := &fakePITRRestorer{}
	r := newTestPITRRunner(st, restorer, &fakePITRRuntime{goneAfter: 1}, nil)

	err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil || !strings.Contains(err.Error(), "is not a backup of") {
		t.Fatalf("RunPITRRestore() error = %v, want a refusal", err)
	}
	if len(st.suspendCalls) != 0 || restorer.gotVolume != "" {
		t.Errorf("suspendCalls = %v, restored volume = %q, want the database untouched", st.suspendCalls, restorer.gotVolume)
	}
	if len(st.finished) != 1 || st.finished[0].status != store.BackupStatusFailed {
		t.Fatalf("finished = %+v, want one failed row", st.finished)
	}
}

type fakeWALFetcher struct {
	err                           error
	gotDB, gotVolume, gotSinceLSN string
	calls                         int
}

func (f *fakeWALFetcher) Fetch(_ context.Context, _ Destination, db, vol, since string) (int, error) {
	f.calls++
	f.gotDB, f.gotVolume, f.gotSinceLSN = db, vol, since
	return 3, f.err
}

func TestPITRRunner_RunPITRRestore_FetchesShippedWALFirst(t *testing.T) {
	baseBackups := map[string]store.BaseBackupHistory{
		"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", LSN: "0/3000100", Status: store.BackupStatusSucceeded},
	}
	targets := map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}}

	t.Run("fetch runs before the database is touched", func(t *testing.T) {
		st := &fakePITRHistoryStore{baseBackups: baseBackups, targets: targets}
		fetch := &fakeWALFetcher{}
		r := newTestPITRRunner(st, &fakePITRRestorer{}, &fakePITRRuntime{goneAfter: 1, recoveringFor: 1}, nil)
		r.WAL = fetch
		r.WALVolume = func(n string) string { return "db-" + n + "-wal-archive" }
		if err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now()); err != nil {
			t.Fatalf("RunPITRRestore() error = %v", err)
		}
		if fetch.calls != 1 || fetch.gotVolume != "db-mydb-wal-archive" || fetch.gotSinceLSN != "0/3000100" || fetch.gotDB != "mydb" {
			t.Errorf("fetch = %+v", fetch)
		}
	})

	t.Run("fetch failure aborts before suspending", func(t *testing.T) {
		st := &fakePITRHistoryStore{baseBackups: baseBackups, targets: targets}
		r := newTestPITRRunner(st, &fakePITRRestorer{}, &fakePITRRuntime{}, nil)
		r.WAL = &fakeWALFetcher{err: errors.New("bucket unreachable")}
		r.WALVolume = func(n string) string { return "db-" + n + "-wal-archive" }
		if err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now()); err == nil {
			t.Fatal("want the fetch failure")
		}
		if len(st.suspendCalls) != 0 {
			t.Errorf("suspendCalls = %v, want none", st.suspendCalls)
		}
	})
}

type removingPITRRuntime struct {
	*fakePITRRuntime
	removed []string
}

func (r *removingPITRRuntime) RemoveVolume(_ context.Context, name string) error {
	r.removed = append(r.removed, name)
	return nil
}

// A cut off restore can only be told apart afterwards if each step is recorded before the next one
// starts, and the old data must outlive any step that was not recorded.
func TestPITRRunner_RunPITRRestore_RecordsEachStep(t *testing.T) {
	down := errors.New("database is locked")
	tests := []struct {
		name          string
		failMark      string
		recoveringFor int
		marks         []string
		suspended     bool
		copyRemoved   bool
		wantErr       string
	}{
		{"promoted", "", 0, []string{"hold", "open", "settle"}, false, true, ""},
		{"rolled back", "", 1_000_000, []string{"hold", "open", "undo", "settle"}, false, true, "was put back"},
		{"hold not recorded", "hold", 0, nil, false, true, "nothing was changed"},
		{"promotion not recorded", "settle", 0, []string{"hold", "open"}, false, false, "restart Levelrail"},
		{"roll back not recorded", "settle", 1_000_000, []string{"hold", "open", "undo"}, true, false, "restart Levelrail"},
		{"stop not recorded", "undo", 1_000_000, []string{"hold", "open"}, true, false, "left stopped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakePITRHistoryStore{
				baseBackups: map[string]store.BaseBackupHistory{
					"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", TargetID: "tgt_1", Status: store.BackupStatusSucceeded},
				},
				targets: map[string]store.BackupTarget{"tgt_1": {ID: "tgt_1"}},
				markErr: map[string]error{tc.failMark: down},
			}
			rt := &removingPITRRuntime{fakePITRRuntime: &fakePITRRuntime{goneAfter: 2, recoveringFor: tc.recoveringFor}}
			restorer := &fakePITRRestorer{}
			r := newTestPITRRunner(st, restorer, rt.fakePITRRuntime, nil)
			r.Runtime = rt
			r.Nudge = func() {
				if n := len(st.suspendCalls); n > 0 && st.suspendCalls[n-1] {
					rt.goneAfter = rt.inspectCalls + 2
				}
			}
			err := r.RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
			if (tc.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
			if !slices.Equal(st.marks, tc.marks) {
				t.Errorf("marks = %v, want %v", st.marks, tc.marks)
			}
			if last := st.suspendCalls[len(st.suspendCalls)-1]; last != tc.suspended {
				t.Errorf("suspended = %v, want %v", last, tc.suspended)
			}
			if (len(rt.removed) == 1) != tc.copyRemoved {
				t.Errorf("removed volumes = %v, want the copy removed: %v", rt.removed, tc.copyRemoved)
			}
			if tc.failMark == "hold" && restorer.gotVolume != "" {
				t.Error("the volume was wiped without a recorded hold")
			}
		})
	}
}

func TestPITRRunner_RunPITRRestore_RefusesWhileAnEarlierOneIsHeld(t *testing.T) {
	st := &fakePITRHistoryStore{
		baseBackups: map[string]store.BaseBackupHistory{"bbh_1": {ID: "bbh_1", DatabaseName: "mydb", Status: store.BackupStatusSucceeded}},
		restores:    []store.PITRRestoreHistory{{ID: "old", Status: store.BackupStatusFailed, HeldVolume: "db-mydb-data", SafetyVolume: "db-mydb-data-safety-0123456789ab"}},
	}
	err := newTestPITRRunner(st, &fakePITRRestorer{}, &fakePITRRuntime{}, nil).
		RunPITRRestore(context.Background(), "pitr_1", "mydb", "db-mydb", "db-mydb-data", "bbh_1", time.Now())
	if err == nil || !strings.Contains(err.Error(), "db-mydb-data-safety-0123456789ab") || len(st.suspendCalls) != 0 {
		t.Fatalf("error = %v, suspends %v, want a refusal naming the copy and nothing touched", err, st.suspendCalls)
	}
}
