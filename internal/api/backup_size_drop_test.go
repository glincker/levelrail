package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestMarkBackupSizeDrops(t *testing.T) {
	ok := func(size int64) backupHistoryResource {
		return backupHistoryResource{Status: store.BackupStatusSucceeded, TargetID: "t", SizeBytes: size}
	}
	failed := backupHistoryResource{Status: store.BackupStatusFailed, TargetID: "t"}
	other := ok(1)
	other.TargetID = "u"
	for _, tc := range []struct {
		name      string
		rows      []backupHistoryResource
		threshold int
		want      int
	}{
		{"far smaller", []backupHistoryResource{ok(10), ok(100), ok(110), ok(90)}, 50, 90},
		{"normal size", []backupHistoryResource{ok(95), ok(100), ok(110), ok(90)}, 50, 0},
		{"too little history", []backupHistoryResource{ok(10), ok(100), ok(100)}, 50, 0},
		{"failed and other targets ignored", []backupHistoryResource{ok(10), failed, other, ok(100), ok(100)}, 50, 0},
		{"turned off", []backupHistoryResource{ok(10), ok(100), ok(100), ok(100)}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			markBackupSizeDrops(tc.rows, sizeDropRule{percent: tc.threshold, window: 5, minHistory: 3})
			if got := tc.rows[0].ShrunkPercent; got != tc.want {
				t.Errorf("shrunk percent = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestMarkBackupSizeDropsWindowAndHistory(t *testing.T) {
	ok := func(size int64) backupHistoryResource {
		return backupHistoryResource{Status: store.BackupStatusSucceeded, TargetID: "t", SizeBytes: size}
	}
	for _, tc := range []struct {
		name string
		rule sizeDropRule
		want int
	}{
		{"short history allowed", sizeDropRule{percent: 50, window: 5, minHistory: 1}, 90},
		{"window of one compares the last only", sizeDropRule{percent: 50, window: 1, minHistory: 3}, 90},
		{"history too short", sizeDropRule{percent: 50, window: 5, minHistory: 3}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []backupHistoryResource{ok(10), ok(100), ok(100)}
			markBackupSizeDrops(rows, tc.rule)
			if got := rows[0].ShrunkPercent; got != tc.want {
				t.Errorf("shrunk percent = %d, want %d", got, tc.want)
			}
		})
	}
}
