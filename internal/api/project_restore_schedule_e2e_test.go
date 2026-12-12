package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// finishingRunner is the backup target double: it records a succeeded history row the way the real runner does.
type finishingRunner struct{ db *store.DB }

func (f finishingRunner) finish(ctx context.Context, h store.BackupHistory) error {
	h.TargetID, h.StartedAt = "bkt_test1", time.Now().UTC().Format(time.RFC3339)
	if err := f.db.StartBackupHistory(ctx, h); err != nil {
		return err
	}
	return f.db.FinishBackupHistory(ctx, h.ID, store.BackupStatusSucceeded, 10, "sum", "", time.Now().UTC().Format(time.RFC3339))
}

func (f finishingRunner) RunVolumeBackup(ctx context.Context, historyID, serviceName, volumeName, _, _, _ string) error {
	return f.finish(ctx, store.BackupHistory{ID: historyID, ResourceKind: store.BackupResourceKindVolume, ServiceName: serviceName, VolumeName: volumeName})
}

func (f finishingRunner) RunBackup(ctx context.Context, historyID, databaseName, _, _, _ string) error {
	return f.finish(ctx, store.BackupHistory{ID: historyID, DatabaseName: databaseName})
}

func seedScheduleProject(t *testing.T, db *store.DB, project, app string, withDB bool) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: project, Name: project, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	svc := store.DesiredService{Name: app, Image: "img:1", Port: 80, ProjectID: project, Volumes: []store.ServiceVolume{{Name: "app-" + app + "-data", ContainerPath: "/data"}}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, app, project); err != nil {
		t.Fatal(err)
	}
	att := store.DeployAttempt{ID: "dep_" + app, ServiceName: app, Image: "img:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Hour)}
	if err := db.SaveDeployAttempt(ctx, att); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddEnvRevision(ctx, app, "tester", []string{"A"}, []byte(`{}`), 10, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if withDB {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: project + "-pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateDatabaseProject(ctx, project+"-pg", project); err != nil {
			t.Fatal(err)
		}
	}
}

// The worker runs the real allowlisted handlers with the system caller, so a handler that
// ignores that caller (as the app read check once did) fails this test instead of the field.
func TestRunScheduledRestorePoint_EndToEndThroughRealHandlers(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	runner := finishingRunner{db: db}
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithBackupRunner(runner), WithServiceVolumeBackupRunner(runner))
	if rt.projectRestorePoints == nil {
		t.Skip("store has no restore point support")
	}
	ctx := context.Background()
	seedBackupTargetForAPI(t, db)
	seedScheduleProject(t, db, "p1", "web", true)
	seedScheduleProject(t, db, "p2", "other", false)
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyProjectRestorePointPollSeconds, json.RawMessage("1"), "test"); err != nil {
		t.Fatal(err)
	}
	pt, err := rt.runScheduledRestorePoint(ctx, "p1", restoreSchedule{Enabled: true, Cron: "0 3 * * *", Keep: 2}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if pt.Status != store.RestorePointReady || pt.CreatedBy != restoreScheduleCreator {
		t.Fatalf("want a ready scheduled point, got status %q error %q by %q", pt.Status, pt.Error, pt.CreatedBy)
	}
	have := map[string]bool{}
	for _, it := range pt.Items {
		if it.Status != store.RestorePointReady {
			t.Errorf("item %s %s is %s: %s", it.Kind, it.Name, it.Status, it.Error)
		}
		have[it.Kind+"/"+it.Name] = true
	}
	for _, want := range []string{"app/web", restoreKindEnv + "/web", "volume/web", "database/p1-pg"} {
		if !have[want] {
			t.Errorf("point lacks item %s, has %v", want, have)
		}
	}
	// A second project's app stays out of reach of this project's worker.
	d := rt.restoreScheduleDoer([]string{"web"}, []string{"p1-pg"})
	for _, path := range []string{"/api/v1/apps/other/deploy-attempts", "/api/v1/apps/other/env/revisions", "/api/v1/databases/p2-pg/backups"} {
		if err := d.Do(ctx, http.MethodGet, path, nil, nil); err == nil {
			t.Errorf("GET %s must be refused for the other project", path)
		}
	}
}
