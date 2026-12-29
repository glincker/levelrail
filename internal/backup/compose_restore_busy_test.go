package backup

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduler_Tick_ComposeBackupWaitsForRestore(t *testing.T) {
	row := store.ComposeServiceBackup{App: "busyshop", Service: "db", Engine: store.EnginePostgres, BackupTargetID: "t", BackupSchedule: "0 * * * *", Enabled: true}
	st := &fakeComposeScheduleStore{fakeScheduleStore: &fakeScheduleStore{}, rows: []store.ComposeServiceBackup{row}}
	run := &fakeComposeScheduledRunner{}
	s := NewScheduler(st, &fakeScheduledRunner{}, nil, nil)
	s.ComposeServices = run

	done, err := TryMarkRestore(ComposeBusyName("busyshop", "db"))
	if err != nil {
		t.Fatalf("TryMarkRestore: %v", err)
	}
	baseTick(t, s, 1)
	baseTick(t, s, 2)
	if len(run.calls) != 0 {
		t.Fatalf("backup ran during a restore: %v", run.calls)
	}
	done()
	baseTick(t, s, 2)
	if len(run.calls) != 1 {
		t.Fatalf("calls after restore = %v, want one", run.calls)
	}
}
