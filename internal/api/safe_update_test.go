package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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
