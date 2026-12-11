package store

import (
	"context"
	"errors"
	"testing"
)

func TestProjectRestorePoints(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	p := ProjectRestorePoint{ID: "rp_1", ProjectID: "prj_a", Label: "l", Status: RestorePointRunning, CreatedAt: "2026-12-11T00:00:00Z"}
	if err := db.CreateProjectRestorePoint(ctx, p); err != nil {
		t.Fatal(err)
	}
	it := ProjectRestorePointItem{PointID: "rp_1", Kind: "volume", Name: "web", Volume: "data", BackupHistoryID: "bkh_1", Status: RestorePointReady}
	if err := db.SaveProjectRestorePointItem(ctx, it); err != nil {
		t.Fatal(err)
	}
	if err := db.SetProjectRestorePointStatus(ctx, "rp_1", RestorePointReady, ""); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetProjectRestorePoint(ctx, "prj_a", "rp_1")
	if err != nil || got.Status != RestorePointReady || len(got.Items) != 1 || got.Items[0].Volume != "data" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if _, err := db.GetProjectRestorePoint(ctx, "prj_other", "rp_1"); !errors.Is(err, ErrProjectRestorePointNotFound) {
		t.Fatalf("foreign project must not find the point, got %v", err)
	}
	if err := db.SetProjectRestorePointRestore(ctx, "rp_1", RestorePointRunning, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.FailInterruptedProjectRestorePoints(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ = db.GetProjectRestorePoint(ctx, "prj_a", "rp_1")
	if got.RestoreStatus != RestorePointFailed || got.RestoreError != "interrupted" {
		t.Fatalf("interrupted restore not failed: %+v", got)
	}
	if err := db.DeleteProjectRestorePoint(ctx, "prj_other", "rp_1"); !errors.Is(err, ErrProjectRestorePointNotFound) {
		t.Fatalf("foreign delete = %v", err)
	}
	if err := db.DeleteProjectRestorePoint(ctx, "prj_a", "rp_1"); err != nil {
		t.Fatal(err)
	}
	list, _ := db.ListProjectRestorePoints(ctx, "prj_a")
	if len(list) != 0 {
		t.Fatalf("list after delete = %d", len(list))
	}
}
