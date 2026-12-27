package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/store"
)

// seedOverdueBackups gives database "main" and volume "web/data" a nightly schedule whose only run failed days ago.
func seedOverdueBackups(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	target := seedBackupTargetForAPI(t, db)
	seedServiceWithVolume(t, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", target.ID, "0 3 * * *", 7, 0, ""); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-5 * 24 * time.Hour).UTC().Format(time.RFC3339)
	for _, h := range []store.BackupHistory{
		{ID: "h-db", DatabaseName: "main", TargetID: target.ID, StartedAt: old},
		{ID: "h-vol", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: target.ID, StartedAt: old},
	} {
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, h.ID, store.BackupStatusFailed, 0, "", "boom", old); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOverdueBackupsFixRunsDatabasesAndVolumes(t *testing.T) {
	db := openTestDB(t)
	dbRunner, volRunner := newFakeBackupRunner(), newFakeVolumeBackupRunner()
	rt := NewRouter(discardLogger(), testBrand(), db, WithFixit(db), WithBackupRunner(dbRunner), WithServiceVolumeBackupRunner(volRunner))
	seedOverdueBackups(t, db)

	check := rt.doctorCheckBackupFreshness(context.Background())
	if check.Status != doctorStatusWarn || !strings.Contains(check.Message, "2 of 2") || strings.Contains(check.Evidence, "web") {
		t.Fatalf("doctor = %+v", check)
	}

	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/"+fixit.OverdueBackupsFixID+"/apply", "{}"))
	var res fixit.Result
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
	dbRunner.awaitCall(t)
	if c := volRunner.awaitCall(t); c.serviceName != "web" || c.volumeName != "data" || c.targetID == "" {
		t.Fatalf("volume call = %+v", c)
	}
	// The fake runners write no history, so the items stay late.
	if res.Outcome != fixit.OutcomeStillFailing {
		t.Fatalf("result = %+v", res)
	}
}

func TestOverdueBackupsSkipsPausedAndRunning(t *testing.T) {
	db := openTestDB(t)
	volRunner := newFakeVolumeBackupRunner()
	rt := NewRouter(discardLogger(), testBrand(), db, WithServiceVolumeBackupRunner(volRunner), WithBackupRunner(newFakeBackupRunner()))
	seedOverdueBackups(t, db)
	ctx := context.Background()

	rt.databaseBackups.Store("main", struct{}{})
	err := rt.runOverdueBackup(ctx, fixit.OverdueBackup{Name: "main"})
	if err == nil || !strings.Contains(err.Error(), fixit.ErrBackupRunning.Error()) {
		t.Fatalf("running database: %v", err)
	}
	if err := db.SetServiceVolumeBackupPaused(ctx, "web", "data", true); err != nil {
		t.Fatal(err)
	}
	items, err := rt.overdueBackups(ctx)
	if err != nil || len(items) != 1 || items[0].Volume != "" {
		t.Fatalf("after pause = %+v %v", items, err)
	}
}

func TestOverdueVolumeBackupRefusedDuringRestoreOrImport(t *testing.T) {
	db := openTestDB(t)
	volRunner := newFakeVolumeBackupRunner()
	rt := NewRouter(discardLogger(), testBrand(), db, WithServiceVolumeBackupRunner(volRunner))
	seedOverdueBackups(t, db)
	ctx := context.Background()
	b := fixit.OverdueBackup{Name: "web", Volume: "data"}

	done := backup.MarkImport("web")
	err := rt.runOverdueBackup(ctx, b)
	done()
	if !errors.Is(err, fixit.ErrBackupRunning) {
		t.Fatalf("during import: %v", err)
	}
	if err := db.StartRestoreHistory(ctx, store.RestoreHistory{
		ID: "rsh-open", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		BackupHistoryID: "h-vol", StartedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	if err := rt.runOverdueBackup(ctx, b); !errors.Is(err, fixit.ErrBackupRunning) {
		t.Fatalf("during restore: %v", err)
	}
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/backups", `{"target_id":""}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("manual trigger during restore: %d %s", rec.Code, rec.Body)
	}
	select {
	case c := <-volRunner.calls:
		t.Fatalf("backup ran: %+v", c)
	default:
	}
}
