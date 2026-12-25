package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestPlanRetentionPreviewListsDeletesAndFreedBytes(t *testing.T) {
	rows := []store.BackupHistory{
		{ID: "n", StartedAt: "2026-12-05T10:00:00Z", SizeBytes: 5},
		{ID: "o1", StartedAt: "2026-12-04T10:00:00Z", SizeBytes: 7},
		{ID: "o2", StartedAt: "2026-12-03T10:00:00Z", SizeBytes: 9},
		{ID: "p", StartedAt: "2026-12-01T10:00:00Z", SizeBytes: 11},
	}
	res := planRetentionPreview("app", "data", backup.RetentionPolicy{Daily: 1}, rows, map[string]bool{"p": true}, nil)
	if res.DeleteCount != 2 || res.FreedBytes != 16 || res.KeepCount != 2 {
		t.Fatalf("got %+v", res)
	}
	if res.Items[0].ID != "n" || res.Items[0].Reasons[0] != backup.ReasonNewest {
		t.Fatalf("newest not kept: %+v", res.Items[0])
	}
	kept := planRetentionPreview("app", "data", backup.RetentionPolicy{Daily: 1}, rows, map[string]bool{"p": true}, map[string]string{"o1": store.BackupKeptReferenced})
	if kept.DeleteCount != 1 || kept.FreedBytes != 9 || kept.KeepCount != 3 || kept.Items[1].Action != retentionActionKeep || kept.Items[1].Reasons[0] != "referenced" {
		t.Fatalf("a backup still in use must stay without changing the others: %+v", kept)
	}
	if off := planRetentionPreview("a", "d", backup.RetentionPolicy{}, rows, nil, nil); off.DeleteCount != 0 || off.Active {
		t.Fatalf("empty policy must delete nothing: %+v", off)
	}
}
