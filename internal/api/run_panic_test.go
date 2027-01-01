package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestFailRunHelpers_FindRunByID(t *testing.T) {
	rt, db := newTestRouterWithCloneRestoreRunner(t, nil)
	ctx := context.Background()
	backup := seedSucceededBackupForCloneRestore(t, db, "mydb")
	at := "2026-08-14T01:00:00Z"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.StartCloneRestore(ctx, store.CloneRestore{ID: "clr_1", SourceDatabaseName: "mydb", NewDatabaseName: "copy", BackupHistoryID: backup.ID, StartedAt: at}))
	must(db.StartVolumeCloneRestore(ctx, store.VolumeCloneRestore{ID: "vcr_1", SourceServiceName: "web", SourceVolumeName: "data", NewVolumeName: "data2", BackupHistoryID: backup.ID, StartedAt: at}))
	must(db.StartComposeServiceBackupRun(ctx, store.ComposeServiceBackupRun{ID: "csr_1", App: "shop", Service: "db", TargetID: backup.TargetID, ObjectKey: "k/1", StartedAt: at}))

	rt.failCloneRestoreRun("clr_1")
	rt.failVolumeCloneRestoreRun("vcr_1")
	rt.failComposeBackupRun("csr_1")
	rt.failBackupRun(backup.ID)

	clone, err := db.GetCloneRestore(ctx, "clr_1")
	must(err)
	volume, err := db.GetVolumeCloneRestore(ctx, "vcr_1")
	must(err)
	compose, err := db.GetComposeServiceBackupRun(ctx, "csr_1")
	must(err)
	for name, got := range map[string][2]string{
		"clone":   {clone.Status, clone.Error},
		"volume":  {volume.Status, volume.Error},
		"compose": {compose.Status, compose.Error},
	} {
		if got[0] != store.BackupStatusFailed || got[1] != panicRunMessage {
			t.Errorf("%s run = %q %q, want failed with the panic message", name, got[0], got[1])
		}
	}
	saved, err := db.GetBackupHistory(ctx, backup.ID)
	must(err)
	if saved.Status != store.BackupStatusSucceeded {
		t.Errorf("finished backup = %q, want it kept", saved.Status)
	}
}
