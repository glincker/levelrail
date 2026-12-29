package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSetBackupEmpty(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	h := seedSucceededBackupHistory(t, db)

	got, err := db.GetBackupHistory(ctx, h.ID)
	if err != nil || got.Empty {
		t.Fatalf("before: empty = %v, err = %v, want not empty", got.Empty, err)
	}
	if err := db.SetBackupEmpty(ctx, h.ID); err != nil {
		t.Fatalf("SetBackupEmpty: %v", err)
	}
	list, err := db.ListSucceededBackups(ctx)
	if err != nil || len(list) != 1 || !list[0].Empty {
		t.Fatalf("after: list = %+v, err = %v, want one empty row", list, err)
	}
	if err := db.SetBackupEmpty(ctx, "bkh_missing"); !errors.Is(err, ErrBackupHistoryNotFound) {
		t.Fatalf("missing row: err = %v", err)
	}
}

func TestPruneServiceVolume_EmptyNeverPushesOutReal(t *testing.T) {
	cases := []struct {
		name      string
		keep      int
		olderThan time.Time
	}{
		{name: "count", keep: 1},
		{name: "age", olderThan: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			target := seedBackupTarget(t, db)
			add := func(id, day string, empty bool) {
				at := "2026-12-" + day + "T00:00:00Z"
				if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: target.ID, ObjectKey: id, StartedAt: at}); err != nil {
					t.Fatal(err)
				}
				if empty {
					if err := db.SetBackupEmpty(ctx, id); err != nil {
						t.Fatal(err)
					}
				}
				if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", at); err != nil {
					t.Fatal(err)
				}
			}
			add("real", "01", false)
			add("empty1", "02", true)
			add("empty2", "03", true)

			if _, err := db.PruneServiceVolumeBackupHistory(ctx, "web", "data", tc.keep, tc.olderThan); err != nil {
				t.Fatal(err)
			}
			if _, err := db.GetBackupHistory(ctx, "real"); err != nil {
				t.Fatalf("the only backup with files was pruned: %v", err)
			}
		})
	}
}
