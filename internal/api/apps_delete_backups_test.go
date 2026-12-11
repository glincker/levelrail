package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeleteApp_DeleteDataRemovesVolumeBackupSchedules(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedServiceWithVolume(t, db)
	ctx := context.Background()
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", "", "0 3 * * *", 3, 0, ""); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web?delete_data=true&confirm=web", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d, body = %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetServiceVolumeBackupSchedule(ctx, "web", "data"); !errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		t.Fatalf("schedule after delete with data: err = %v, want not found", err)
	}
}
