package api

import (
	"context"
	"net/http"
	"testing"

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
