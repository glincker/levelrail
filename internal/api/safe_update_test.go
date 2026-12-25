package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type recordingVolumeBackup struct{ db *store.DB }

func (f recordingVolumeBackup) RunVolumeBackup(ctx context.Context, historyID, service, volume, _, targetID, _ string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if err := f.db.StartBackupHistory(ctx, store.BackupHistory{
		ID: historyID, ResourceKind: store.BackupResourceKindVolume, ServiceName: service, VolumeName: volume,
		TargetID: targetID, Status: store.BackupStatusRunning, StartedAt: now,
	}); err != nil {
		return err
	}
	return f.db.FinishBackupHistory(ctx, historyID, store.BackupStatusSucceeded, 1, "", "", now)
}

// A forced bad update: snapshot, apply, never becomes ready, roll back, restore the data.
func TestTemplateUpgrade_BadUpdateRollsBackAndRestoresSnapshot(t *testing.T) {
	t.Setenv(envTemplateUpgradePoll, "10ms")
	t.Setenv(envTemplateUpgradeTimeout, "100ms")
	volumes := "]\n    volumes: [\"data:/data\"]\nvolumes:\n  data: {}\n#"
	addCapTemplate(t, "", volumes)
	rt, db := newTestRouterWithComposeSecrets(t)
	restore := newFakeVolumeRestoreRunner()
	rt.serviceVolumeBackupRunner = recordingVolumeBackup{db}
	rt.serviceVolumeRestoreRunner = restore
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "tgt_1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	cookie := loginTestSession(t, rt, db)
	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/service-templates/captpl/install", `{"name":"safe","domains":{"web":"s.example.com"}}`, http.StatusOK)
	replaceCapTemplate(t, "", volumes, "nginx:1.27.1")

	composeDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/safe/template-upgrade", `{"accept_risk":true,"restore_data":true}`, http.StatusAccepted)

	snaps, err := db.ListPredeploySnapshots(context.Background(), "safe")
	if err != nil || len(snaps) != 1 || snaps[0].Status != store.PredeploySnapshotSucceeded {
		t.Fatalf("snapshots = %+v, %v; want one succeeded", snaps, err)
	}
	if got := restore.awaitCall(t); got.backupHistoryID != snaps[0].BackupHistoryID {
		t.Fatalf("restored backup %q, want %q", got.backupHistoryID, snaps[0].BackupHistoryID)
	}
	var run templateUpgradeRun
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		raw := composeDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/safe/template-upgrade/run", "", http.StatusOK)
		if err := json.Unmarshal(raw, &run); err != nil {
			t.Fatal(err)
		}
		if run.State != upgradeStateWatching {
			break
		}
	}
	if run.State != upgradeStateRolledBack || !strings.Contains(run.Message, "did not become ready") || !strings.Contains(run.Message, "restored") {
		t.Fatalf("run = %+v, want rolled back, saying why and that data was restored", run)
	}
	svc, err := db.GetDesiredService(context.Background(), "safe-web")
	if err != nil || svc.Image != "nginx:1.27.0" {
		t.Fatalf("service image = %v, %v; want the previous one", svc, err)
	}
}

// discardBackup is the archive and the upload side of a real backup runner.
type discardBackup struct{}

func (discardBackup) Archive(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("tar")), nil
}

func (discardBackup) ArchiveExcluding(context.Context, string, []string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("tar")), nil
}

func (discardBackup) Upload(_ context.Context, _ backup.Destination, _ string, r io.Reader, _ int64) error {
	_, err := io.Copy(io.Discard, r)
	return err
}

// A rollback replaces the whole volume, so the snapshots behind it must hold what the policy leaves out.
func TestSafetySnapshotsIgnoreUserExcludes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	runner := &backup.Runner{
		Store: db, Uploader: discardBackup{}, VolumeArchiver: discardBackup{},
		Volume: &backup.VolumeBackupOptions{Policies: db},
	}
	rt := NewRouter(discardLogger(), testBrand(), db, WithServiceVolumeBackupRunner(runner))
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt_1", Name: "disk", Endpoint: store.LocalEndpointScheme + "/backups"}); err != nil {
		t.Fatal(err)
	}
	seedScheduleProject(t, db, "p1", "web", false)
	if err := db.SetVolumeBackupPolicy(ctx, store.VolumeBackupPolicy{ServiceName: "web", VolumeName: "data", Excludes: []string{"cache"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyProjectRestorePointPollSeconds, json.RawMessage("1"), "test"); err != nil {
		t.Fatal(err)
	}
	excludes := func(id string) string {
		t.Helper()
		paths, err := db.GetBackupExcludes(ctx, id)
		if err != nil {
			t.Fatalf("excludes of %q: %v", id, err)
		}
		return strings.Join(paths, ",")
	}

	if err := runner.RunVolumeBackup(ctx, "bkh_plain", "web", "data", "app-web-data", "tgt_1", ""); err != nil {
		t.Fatal(err)
	}
	if got := excludes("bkh_plain"); got != "cache" {
		t.Fatalf("an ordinary backup left out %q, want cache", got)
	}

	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := rt.backupVolumeNow(ctx, *svc, "data", "tgt_1")
	if err != nil {
		t.Fatal(err)
	}
	if got := excludes(id); got != "" {
		t.Errorf("the upgrade snapshot left out %q", got)
	}

	pt, err := rt.runScheduledRestorePoint(ctx, "p1", restoreSchedule{Enabled: true, Cron: "0 3 * * *", Keep: 2}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range pt.Items {
		if it.Kind == "volume" {
			found = true
			if got := excludes(it.BackupHistoryID); got != "" || it.Status != store.RestorePointReady {
				t.Errorf("restore point item %+v left out %q", it, got)
			}
		}
	}
	if !found {
		t.Fatal("the restore point holds no volume")
	}
}
