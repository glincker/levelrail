package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// claimProbe reports whether a restore could start while the dump runs.
type claimProbe struct{ seen chan error }

func (p claimProbe) RunBackup(_ context.Context, _, name, _, _, _ string) error {
	end, err := backup.TryMarkRestore(name)
	if err == nil {
		end()
	}
	p.seen <- err
	return nil
}

func TestEveryBackupPathAndARestoreExcludeEachOther(t *testing.T) {
	const name = "claim-paths-db"
	probe := claimProbe{seen: make(chan error, 1)}
	rt, db := newTestRouterWithBackupRunner(t, probe)
	cookie := loginTestSession(t, rt, db)
	target := seedBackupTargetForAPI(t, db)
	seedDatabase(t, db, name)
	if err := db.SetDatabaseBackupSchedule(t.Context(), name, target.ID, "", 0, 0); err != nil {
		t.Fatal(err)
	}

	// Each path reports whether it was refused.
	paths := map[string]func() bool{
		"bulk": func() bool {
			_, resp := dbBulkCall(t, rt, cookie, `{"action":"backup","names":["`+name+`"]}`)
			if len(resp.Results) != 1 {
				t.Fatalf("results = %+v", resp.Results)
			}
			return resp.Results[0].Status == bulkStatusSkipped
		},
		"pipeline": func() bool {
			_, err := rt.Backup(t.Context(), name, target.ID, "", func(string) {})
			return err != nil
		},
		"pre-deploy": func() bool {
			row := rt.snapshotOneDatabase(t.Context(), "web", "", target.ID, name)
			return row.Status == store.PredeploySnapshotFailed && row.Error == msgBackupBusyDatabase
		},
	}
	for path, refused := range paths {
		endRestore, err := backup.TryMarkRestore(name)
		if err != nil {
			t.Fatalf("%s: restore on an idle database: %v", path, err)
		}
		if !refused() || len(probe.seen) != 0 {
			t.Errorf("%s: backup started during a restore", path)
		}
		endRestore()

		if refused() {
			t.Errorf("%s: backup refused on an idle database", path)
		}
		select {
		case err := <-probe.seen:
			if !errors.Is(err, backup.ErrBackupInProgress) {
				t.Errorf("%s: restore during the backup: err = %v, want ErrBackupInProgress", path, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: runner not called", path)
		}
		waitRestorable(t, path, name)
	}
}

// waitRestorable waits for a background backup to drop its claim.
func waitRestorable(t *testing.T, path, name string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		end, err := backup.TryMarkRestore(name)
		if err == nil {
			end()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: database still held after its backup: %v", path, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
