package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduler_Tick_RunsOnceAfterADatabaseImportEnds(t *testing.T) {
	st := &fakeScheduleStore{dbs: []store.DesiredDatabase{scheduledDB("main", "0 3 * * *", 0)}}
	runner := &fakeScheduledRunner{}
	s := NewScheduler(st, runner, nil, nil)
	now := time.Date(2026, 8, 15, 1, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	tick := func(at time.Time, runs int) {
		t.Helper()
		now = at
		if err := s.Tick(context.Background()); err != nil || len(runner.calls) != runs {
			t.Fatalf("at %s: err = %v, runs = %d, want %d", at, err, len(runner.calls), runs)
		}
	}
	tick(now, 0)
	release := MarkImport(DatabaseBusyKey("main"))
	due := time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC)
	tick(due, 0)
	tick(due.Add(time.Minute), 0)
	release()
	tick(due.Add(2*time.Minute), 1)
	tick(due.Add(3*time.Minute), 1)
}

func TestScheduler_Tick_RunsOnceAfterAVolumeImportEnds(t *testing.T) {
	st := &fakeScheduleStore{
		volumes: []store.ServiceVolumeBackupConfig{scheduledVolume(0)}, resolveVolumeName: map[string]string{"web/data": "app-web-data"},
	}
	runner := &fakeScheduledRunner{}
	s := NewScheduler(st, runner, nil, nil)
	now := time.Date(2026, 8, 15, 2, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	tick := func(at time.Time, runs int) {
		t.Helper()
		now = at
		if err := s.Tick(context.Background()); err != nil || len(runner.volumeCalls) != runs {
			t.Fatalf("at %s: err = %v, runs = %d, want %d", at, err, len(runner.volumeCalls), runs)
		}
	}
	tick(now, 0)
	release := MarkImport("web")
	due := time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC)
	tick(due, 0)
	release()
	tick(due.Add(time.Minute), 1)
	tick(due.Add(2*time.Minute), 1)
}

func TestScheduler_Tick_RunsBaseBackupOnceAfterADatabaseImportEnds(t *testing.T) {
	d := store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, PITREnabled: true, BaseBackupSchedule: "0 3 * * *", BackupTargetID: "bkt_dump"}
	base := &fakeScheduledBaseBackups{}
	s := NewScheduler(&fakeBaseScheduleStore{fakeScheduleStore: &fakeScheduleStore{}, baseDBs: []store.DesiredDatabase{d}}, &fakeScheduledRunner{}, nil, nil)
	s.BaseBackups = base
	now := time.Date(2026, 8, 15, 1, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	tick := func(at time.Time, runs int) {
		t.Helper()
		now = at
		if err := s.Tick(context.Background()); err != nil || len(base.calls) != runs {
			t.Fatalf("at %s: err = %v, runs = %d, want %d", at, err, len(base.calls), runs)
		}
	}
	tick(now, 0)
	release := MarkImport(DatabaseBusyKey("main"))
	due := time.Date(2026, 8, 15, 3, 0, 0, 0, time.UTC)
	tick(due, 0)
	tick(due.Add(time.Minute), 0)
	release()
	tick(due.Add(2*time.Minute), 1)
	tick(due.Add(3*time.Minute), 1)
}

func TestScheduler_Tick_KeepsBackupsDueWhileARestoreStopsTheDatabase(t *testing.T) {
	d := scheduledDB("main", "0 3 * * *", 0)
	d.Suspended = true
	b := store.DesiredDatabase{Name: "pitr", Engine: store.EnginePostgres, PITREnabled: true, BaseBackupSchedule: "0 3 * * *", BackupTargetID: "t", Suspended: true}
	st := &fakeBaseScheduleStore{fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{d}}, baseDBs: []store.DesiredDatabase{b}}
	dumps, bases := &fakeScheduledRunner{}, &fakeScheduledBaseBackups{}
	s := NewScheduler(st, dumps, nil, nil)
	s.BaseBackups = bases

	baseTick(t, s, 1)
	endDump, endBase := MarkImport(DatabaseBusyKey("main")), MarkImport(DatabaseBusyKey("pitr"))
	baseTick(t, s, 3)
	if len(dumps.calls)+len(bases.calls) != 0 {
		t.Fatalf("ran %d dumps and %d base backups during a restore", len(dumps.calls), len(bases.calls))
	}
	endDump()
	endBase()
	st.dbs[0].Suspended, st.baseDBs[0].Suspended = false, false
	baseTick(t, s, 4)
	baseTick(t, s, 5)
	if len(dumps.calls) != 1 || len(bases.calls) != 1 {
		t.Fatalf("after the restore: %d dumps and %d base backups, want one each", len(dumps.calls), len(bases.calls))
	}
	for _, name := range []string{"main", "pitr"} {
		end, err := TryMarkRestore(name)
		if err != nil {
			t.Fatalf("%s still held after its backup: %v", name, err)
		}
		end()
	}
}
