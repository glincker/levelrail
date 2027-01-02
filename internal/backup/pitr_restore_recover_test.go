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
}

func (r *heldRuntime) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	d, err := r.db.GetDesiredDatabase(ctx, "pg")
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

func TestRecoverHeldRestores(t *testing.T) {
	t.Parallel()
	const old, restored = "old", "restored"
	for name, tc := range map[string]struct {
		forked, stopped, signal, copyGone, copyPartial bool
		inRecovery                                     string
		data, status, fork                             string
		suspended, held                                bool
	}{
		"cut off after the wipe":              {data: old, status: store.BackupStatusFailed},
		"cut off after the promote":           {forked: true, inRecovery: "f", data: restored, status: store.BackupStatusSucceeded, fork: store.PITRForkKept},
		"never promoted":                      {forked: true, inRecovery: "t", signal: true, data: old, status: store.BackupStatusFailed, fork: store.PITRForkUndone},
		"promotion unknown":                   {forked: true, inRecovery: "", data: restored, status: store.BackupStatusFailed, fork: store.PITRForkOpen, held: true},
		"stopped by a person after it forked": {forked: true, stopped: true, data: restored, status: store.BackupStatusFailed, fork: store.PITRForkOpen, suspended: true, held: true},
		"copy missing":                        {copyGone: true, data: restored, status: store.BackupStatusFailed, suspended: true, held: true},
		"copy not complete":                   {copyPartial: true, data: restored, status: store.BackupStatusFailed, suspended: true, held: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			rt := &heldRuntime{shellRuntime: newShellRuntime(t), db: db, inRecovery: tc.inRecovery}
			rt.write(heldVolume, "data", old)
			safety, err := takeSafetyCopy(ctx, rt, heldVolume, "helper")
			if err != nil {
				t.Fatal(err)
			}
			rt.write(heldVolume, "data", restored)
			if tc.signal {
				rt.write(heldVolume, "recovery.signal", "")
			}
			if tc.copyPartial {
				if err := os.Remove(filepath.Join(rt.dir(safety.volume), safetyCompleteFile)); err != nil {
					t.Fatal(err)
				}
			}
			if tc.copyGone {
				_ = rt.RemoveVolume(ctx, safety.volume)
				rt.deleted = nil
			}
			rt.left = []docker.ContainerState{{ID: "restore-helper", Name: writerName(pitrHelperName+"-", heldVolume, "0123456789ab")}}

			mustDo := func(errs ...error) {
				t.Helper()
				for _, err := range errs {
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			mustDo(
				db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}),
				db.StartPITRRestoreHistory(ctx, store.PITRRestoreHistory{ID: "p1", DatabaseName: "pg", StartedAt: "2027-01-01T10:00:00Z"}),
				db.UpdateDatabaseSuspended(ctx, "pg", true),
				db.HoldPITRRestore(ctx, "p1", heldVolume, safety.volume),
			)
			if tc.forked {
				mustDo(db.OpenPITRFork(ctx, "p1", "pg", "2027-01-01T10:05:00Z"), db.UpdateDatabaseSuspended(ctx, "pg", tc.stopped))
			}
			// Boot marks every running restore failed before the recovery runs.
			mustDo(db.FinishPITRRestoreHistory(ctx, "p1", store.BackupStatusFailed, "restart", "2027-01-01T10:06:00Z"))

			r := &PITRRunner{Store: db, Runtime: rt, PollInterval: time.Millisecond, TeardownTimeout: 50 * time.Millisecond,
				StartupTimeout: 50 * time.Millisecond, PromoteTimeout: 50 * time.Millisecond}
			r.RecoverHeldRestores(ctx, slog.New(slog.DiscardHandler), func(n string) string { return "db-" + n })()

			h, err := db.GetPITRRestoreHistory(ctx, "p1")
			mustDo(err)
			d, err := db.GetDesiredDatabase(ctx, "pg")
			mustDo(err)
			data, err := os.ReadFile(filepath.Join(rt.dir(heldVolume), "data"))
			mustDo(err)
			if string(data) != tc.data || h.Status != tc.status || h.ForkState != tc.fork || d.Suspended != tc.suspended || (h.HeldVolume != "") != tc.held {
				t.Errorf("data %q suspended %v row %+v, want %+v", data, d.Suspended, h, tc)
			}
			if want := !tc.held; slices.Contains(rt.deleted, safety.volume) != want || len(rt.deleted) > 1 {
				t.Errorf("deleted volumes %v, want the copy deleted: %v", rt.deleted, want)
			}
			if !tc.held && !slices.Contains(rt.removed, "restore-helper") {
				t.Error("the old restore container was left writing to the volume")
			}
			patterns, err := UnfinishedRestorePatterns(ctx, db)
			mustDo(err)
			if slices.Contains(patterns, SafetyCopyPattern(heldVolume)) != tc.held {
				t.Errorf("kept volumes %v, want the copy listed: %v", patterns, tc.held)
			}
		})
	}
}
