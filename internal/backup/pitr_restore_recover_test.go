package backup

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	heldContainer = "db-pg"
	heldVolume    = "db-pg-data"
)

// heldRuntime runs the helper scripts for real. The database container is up while the store says it is not stopped.
type heldRuntime struct {
	*shellRuntime
	db         *store.DB
	inRecovery string
	deleted    []string
	// Postgres promotes in the moment it is being stopped: it removes recovery.signal.
	promoteOnStop bool
}

func (r *heldRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	d, err := r.db.GetDesiredDatabase(ctx, "pg")
	if err == nil && d.Suspended && r.promoteOnStop {
		_ = os.Remove(filepath.Join(r.root, heldVolume, "recovery.signal"))
	}
	if err != nil || d.Suspended || name != heldContainer {
		return nil, err
	}
	return &docker.ContainerState{Name: name, Running: true}, nil
}

func (r *heldRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if id == heldContainer {
		return io.NopCloser(strings.NewReader(r.inRecovery)), nil
	}
	return r.shellRuntime.Exec(ctx, id, cmd)
}

func (r *heldRuntime) VolumeExists(_ context.Context, name string) (bool, error) {
	_, err := os.Stat(filepath.Join(r.root, name))
	return err == nil, nil
}

func (r *heldRuntime) RemoveVolume(_ context.Context, name string) error {
	r.deleted = append(r.deleted, name)
	return os.RemoveAll(filepath.Join(r.root, name))
}

const (
	heldOld      = "old"
	heldRestored = "restored"
	heldForkedAt = "2027-01-01T10:05:00Z"
)

type heldSetup struct {
	forked, stopped, stopping, signal, copyGone, copyPartial, promoteOnStop bool
	inRecovery                                                              string
}

type heldFixture struct {
	db     *store.DB
	rt     *heldRuntime
	copy   string
	runner *PITRRunner
}

func newHeldFixture(t *testing.T, in heldSetup) *heldFixture {
	t.Helper()
	ctx := context.Background()
	mustDo := func(errs ...error) {
		t.Helper()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	mustDo(err)
	t.Cleanup(func() { _ = db.Close() })
	rt := &heldRuntime{shellRuntime: newShellRuntime(t), db: db, inRecovery: in.inRecovery}
	rt.write(heldVolume, "data", heldOld)
	safety, err := takeSafetyCopy(ctx, rt, heldVolume, "helper")
	mustDo(err)
	rt.write(heldVolume, "data", heldRestored)
	if in.signal {
		rt.write(heldVolume, "recovery.signal", "")
	}
	if in.copyPartial {
		mustDo(os.Remove(filepath.Join(rt.dir(safety.volume), safetyCompleteFile)))
	}
	if in.copyGone {
		_ = rt.RemoveVolume(ctx, safety.volume)
		rt.deleted = nil
	}
	rt.left = []docker.ContainerState{{ID: "restore-helper", Name: writerName(pitrHelperName+"-", heldVolume, "0123456789ab")}}

	mustDo(
		db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}),
		db.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{ID: "p1", DatabaseName: "pg", StartedAt: "2027-01-01T10:00:00Z"}),
		db.UpdateDatabaseSuspended(ctx, "pg", true),
		db.HoldPITRRestore(ctx, "p1", heldVolume, safety.volume),
	)
	if in.forked {
		mustDo(db.OpenPITRFork(ctx, "p1", "pg", heldForkedAt), db.UpdateDatabaseSuspended(ctx, "pg", in.stopped))
	}
	if in.stopping {
		mustDo(db.StopPITRFork(ctx, "p1", "pg"))
	}
	// Boot marks every running restore failed before the recovery runs.
	mustDo(db.FinishPITRRestoreHistory(ctx, "p1", store.BackupStatusFailed, "restart", "2027-01-01T10:06:00Z"))
	rt.promoteOnStop = in.promoteOnStop

	r := &PITRRunner{Store: db, Runtime: rt, PollInterval: time.Millisecond, TeardownTimeout: 50 * time.Millisecond,
		StartupTimeout: 50 * time.Millisecond, PromoteTimeout: 50 * time.Millisecond}
	return &heldFixture{db: db, rt: rt, copy: safety.volume, runner: r}
}

func (f *heldFixture) boot() {
	f.runner.RecoverHeldRestores(context.Background(), slog.New(slog.DiscardHandler), func(n string) string { return "db-" + n })()
}

type heldState struct {
	data, status, fork string
	suspended, held    bool
}

// check also asserts what survives: the copy is deleted exactly when the hold is over.
func (f *heldFixture) check(t *testing.T, want heldState) {
	t.Helper()
	ctx := context.Background()
	h, err := f.db.GetPITRRestoreHistory(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.db.GetDesiredDatabase(ctx, "pg")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.rt.dir(heldVolume), "data"))
	if err != nil {
		t.Fatal(err)
	}
	got := heldState{data: string(data), status: h.Status, fork: h.ForkState, suspended: d.Suspended, held: h.HeldVolume != ""}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if deleted := !want.held; slices.Contains(f.rt.deleted, f.copy) != deleted || len(f.rt.deleted) > 1 {
		t.Errorf("deleted volumes %v, want the copy deleted: %v", f.rt.deleted, deleted)
	}
	patterns, err := UnfinishedRestorePatterns(ctx, f.db)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(patterns, SafetyCopyPattern(heldVolume)) != want.held {
		t.Errorf("kept volumes %v, want the copy listed: %v", patterns, want.held)
	}
}

// Not parallel, like the other recovery tests: they share the process wide restore lock of one container.
func TestRecoverHeldRestores(t *testing.T) {
	const failed, succeeded = store.BackupStatusFailed, store.BackupStatusSucceeded
	const old, restored = heldOld, heldRestored
	for name, tc := range map[string]struct {
		in   heldSetup
		want heldState
	}{
		"cut off after the wipe": {want: heldState{data: old, status: failed}},
		"cut off after the promote": {heldSetup{forked: true, inRecovery: "f"},
			heldState{data: restored, status: succeeded, fork: store.PITRForkKept}},
		"never promoted": {heldSetup{forked: true, inRecovery: "t", signal: true},
			heldState{data: old, status: failed, fork: store.PITRForkUndone}},
		"promotion unknown": {heldSetup{forked: true},
			heldState{data: restored, status: failed, fork: store.PITRForkOpen, held: true}},
		"stopped by a person after it forked": {heldSetup{forked: true, stopped: true},
			heldState{data: restored, status: failed, fork: store.PITRForkOpen, suspended: true, held: true}},
		"cut off while stopping, never promoted": {heldSetup{forked: true, stopping: true, signal: true},
			heldState{data: old, status: failed, fork: store.PITRForkUndone}},
		"cut off while stopping, promoted": {heldSetup{forked: true, stopping: true},
			heldState{data: restored, status: failed, fork: store.PITRForkOpen, held: true}},
		"copy missing": {heldSetup{copyGone: true},
			heldState{data: restored, status: failed, suspended: true, held: true}},
		"copy not complete": {heldSetup{copyPartial: true},
			heldState{data: restored, status: failed, suspended: true, held: true}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHeldFixture(t, tc.in)
			f.boot()
			f.check(t, tc.want)
			if !tc.want.held && !slices.Contains(f.rt.removed, "restore-helper") {
				t.Error("the old restore container was left writing to the volume")
			}
		})
	}
}

func TestRecoverHeldRestorePromotedWhileStopping(t *testing.T) {
	f := newHeldFixture(t, heldSetup{forked: true, signal: true, inRecovery: "t", promoteOnStop: true})
	f.boot()
	f.check(t, heldState{data: heldRestored, status: store.BackupStatusFailed, fork: store.PITRForkOpen, held: true})
	h, err := f.db.GetPITRRestoreHistory(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if h.ForkedAt != heldForkedAt {
		t.Errorf("forked at %q, want the time the fork happened", h.ForkedAt)
	}

	f.rt.inRecovery, f.rt.promoteOnStop = "f", false
	f.boot()
	f.check(t, heldState{data: heldRestored, status: store.BackupStatusSucceeded, fork: store.PITRForkKept})
}

func TestRecoverHeldRestoreRetriesAFailedRecord(t *testing.T) {
	const historyWrite = "CREATE TRIGGER boom BEFORE UPDATE OF status ON pitr_restore_history BEGIN SELECT RAISE(ABORT, 'boom'); END"
	const startWrite = "CREATE TRIGGER boom BEFORE UPDATE OF suspended ON desired_databases WHEN NEW.suspended = 0 BEGIN SELECT RAISE(ABORT, 'boom'); END"
	const failed, succeeded = store.BackupStatusFailed, store.BackupStatusSucceeded
	for name, tc := range map[string]struct {
		in          heldSetup
		trigger     string
		stuck, want heldState
	}{
		"history of a put back": {trigger: historyWrite,
			stuck: heldState{data: heldOld, status: failed, suspended: true, held: true},
			want:  heldState{data: heldOld, status: failed}},
		"start after a put back": {trigger: startWrite,
			stuck: heldState{data: heldOld, status: failed, suspended: true, held: true},
			want:  heldState{data: heldOld, status: failed}},
		"history of a promoted restore": {in: heldSetup{forked: true, inRecovery: "f"}, trigger: historyWrite,
			stuck: heldState{data: heldRestored, status: failed, fork: store.PITRForkOpen, held: true},
			want:  heldState{data: heldRestored, status: succeeded, fork: store.PITRForkKept}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newHeldFixture(t, tc.in)
			if _, err := f.db.ExecContext(ctx, tc.trigger); err != nil {
				t.Fatal(err)
			}
			f.boot()
			f.check(t, tc.stuck)

			if _, err := f.db.ExecContext(ctx, "DROP TRIGGER boom"); err != nil {
				t.Fatal(err)
			}
			f.boot()
			f.check(t, tc.want)
		})
	}
}
