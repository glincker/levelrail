package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/store"
)

func TestRehydrateInventory_LeavesSafetyBackupsOut(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	seedVolumeBackup(t, db, "bkh_keep", store.BackupStatusSucceeded)
	ctx := context.Background()
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bkh_safety", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: "bkt_test1", ObjectKey: "k/safety", StartedAt: "2026-08-15T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetBackupLabel(ctx, "bkh_safety", safetyBackupLabel); err != nil {
		t.Fatal(err)
	}
	got, err := rehydrateInventory{rt}.Backups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "bkh_keep" {
		t.Fatalf("backups = %+v, want only bkh_keep", got)
	}
}

func TestHandleRehydrate_RefusesBodiesItCannotFullyRead(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	const base = "/api/v1/control-plane/rehydrate/"
	for _, body := range []string{`{"only_faild":true}`, `{"only_failed":`, `{"only_failed":"yes"}`, `{} {}`, `{}x`} {
		for _, path := range []string{"plan", "run"} {
			if rec := do(t, rt, cookie, http.MethodPost, base+path, body); rec.Code != http.StatusBadRequest {
				t.Errorf("%s %q = %d %s, want 400", path, body, rec.Code, rec.Body.String())
			}
		}
	}
	for _, body := range []string{"", `{"allow_stale":true,"only_failed":true}`} {
		if rec := do(t, rt, cookie, http.MethodPost, base+"plan", body); rec.Code != http.StatusOK {
			t.Errorf("plan %q = %d %s, want 200", body, rec.Code, rec.Body.String())
		}
	}
}

func TestRehydrateInventory_ListsVolumesItCannotRestore(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx", Volumes: []store.ServiceVolume{{Name: "external-media", ContainerPath: "/media"}}}); err != nil {
		t.Fatal(err)
	}
	got, err := rehydrateInventory{rt}.Volumes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].NotCovered || got[0].Name != "external-media" {
		t.Fatalf("volumes = %+v, want external-media listed as not covered", got)
	}
}

func TestRestoreMarkers_RollbackKeepsDataButOutdatesTheReport(t *testing.T) {
	t.Parallel()
	at := time.Now().Truncate(time.Second)
	for kind, emptied := range map[string]bool{orphans.HoldKindRestore: true, orphans.HoldKindRollback: false, orphans.HoldKindUpgradeRollback: false} {
		dir := t.TempDir()
		if got, err := restoreMarkedAt(dir)(); err != nil || !got.IsZero() {
			t.Fatalf("no marker = %v, %v", got, err)
		}
		if _, err := orphans.OpenHold(dir, kind, nil, at); err != nil {
			t.Fatal(err)
		}
		if got, err := restoreMarkedAt(dir)(); err != nil || !got.Equal(at) {
			t.Errorf("%s: marked at %v, %v, want %v", kind, got, err, at)
		}
		if got, err := restoreEmptiedAt(dir)(); err != nil || got.IsZero() == emptied {
			t.Errorf("%s: emptied at %v, %v", kind, got, err)
		}
	}
}
