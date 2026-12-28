package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/platformimport/dokployextras"
)

func TestDropScheduledBackupItems(t *testing.T) {
	item := func(kind, source, name string) platformimport.Item {
		return platformimport.Item{Kind: kind, SourceID: source, SourceName: name, Status: platformimport.StatusUnsupported}
	}
	resp := platformImportResponse{
		Report: platformimport.Report{
			Items: []platformimport.Item{
				item("backup-destination", "s3", "S3 destination s3"),
				item("backup-schedule", "a", "main backup 0 3 * * *"),
				item("backup-schedule", "a", "main backup 0 4 * * *"),
				item("backup-schedule", "b", "other backup 0 3 * * *"),
			},
			Counts: map[string]int{platformimport.StatusUnsupported: 4},
		},
		Backups: &dokployextras.BackupImport{Schedules: []dokployextras.BackupSchedule{
			{SourceID: "a", Cron: "0 3 * * *", State: dokployextras.StateCreated},
			{SourceID: "a", Cron: "0 4 * * *", State: dokployextras.StateSkipped},
			{SourceID: "b", Cron: "0 3 * * *", State: dokployextras.StatePending},
		}},
	}
	dropScheduledBackupItems(platformImportRequest{}, &resp)
	if len(resp.Report.Items) != 4 {
		t.Fatalf("without a chosen target items = %+v", resp.Report.Items)
	}
	dropScheduledBackupItems(platformImportRequest{chosenTarget: &dokployextras.ChosenTarget{ID: "t"}}, &resp)
	if len(resp.Report.Items) != 3 || resp.Report.Counts[platformimport.StatusUnsupported] != 3 {
		t.Fatalf("items = %+v counts = %v", resp.Report.Items, resp.Report.Counts)
	}
	for _, it := range resp.Report.Items {
		if it.SourceName == "main backup 0 3 * * *" {
			t.Fatalf("covered schedule still listed")
		}
	}
}
