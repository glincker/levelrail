package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestCoveragePlaces(t *testing.T) {
	row := backup.CoverageRow{LastBackupID: "b1", LastBackupTargetID: "t1"}
	cases := []struct {
		name         string
		row          backup.CoverageRow
		copies       map[string]store.BackupCopy
		places, held int
	}{
		{"no backup", backup.CoverageRow{}, nil, 0, 0},
		{"primary only", row, nil, 1, 1},
		{"copied", row, map[string]store.BackupCopy{"b1": {TargetID: "t2", Status: store.BackupCopySucceeded}}, 2, 2},
		{"copy failed", row, map[string]store.BackupCopy{"b1": {TargetID: "t2", Status: store.BackupCopyFailed}}, 2, 1},
		{"same destination", row, map[string]store.BackupCopy{"b1": {TargetID: "t1", Status: store.BackupCopySucceeded}}, 2, 1},
	}
	for _, c := range cases {
		places, held := coveragePlaces(c.row, c.copies)
		if len(places) != c.places || held != c.held {
			t.Errorf("%s: places=%d held=%d, want %d %d", c.name, len(places), held, c.places, c.held)
		}
	}
}
