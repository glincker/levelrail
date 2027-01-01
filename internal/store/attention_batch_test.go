package store

import (
	"context"
	"fmt"
	"testing"
)

func TestAttentionBatchesMatchPerRowQueries(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveBackupTarget(ctx, BackupTarget{ID: "t", Name: "t", Provider: BackupProviderAWS, Bucket: "b", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{BackupStatusSucceeded, BackupStatusFailed, BackupStatusFailed} {
		for _, name := range []string{"one", "two"} {
			at := fmt.Sprintf("2026-12-0%dT03:00:00Z", i+1)
			if err := db.StartBackupHistory(ctx, BackupHistory{ID: fmt.Sprintf("%s-%d", name, i), DatabaseName: name, TargetID: "t", ObjectKey: "k", StartedAt: at}); err != nil {
				t.Fatal(err)
			}
			if err := db.FinishBackupHistory(ctx, fmt.Sprintf("%s-%d", name, i), status, 0, "", "", at); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := db.RecentDatabaseBackups(ctx, []string{"one", "two", "none"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two", "none"} {
		want, err := db.ListBackupHistory(ctx, name, 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got[name]) != len(want) {
			t.Fatalf("%s: got %d rows, want %d", name, len(got[name]), len(want))
		}
		for i := range want {
			if got[name][i].StartedAt != want[i].StartedAt || got[name][i].Status != want[i].Status {
				t.Errorf("%s row %d = %+v, want %+v", name, i, got[name][i], want[i])
			}
		}
	}

	// The queries with no rows to match still have to parse and bind.
	if _, err := db.RecentServiceVolumeBackups(ctx, []ServiceVolumeKey{{Service: "web", Volume: "data"}}, 2); err != nil {
		t.Error(err)
	}
	if _, err := db.RecentComposeBackupRuns(ctx, []ComposeServiceKey{{App: "shop", Service: "db"}}, 2); err != nil {
		t.Error(err)
	}
	if _, err := db.RecentExternalBackupRuns(ctx, []string{"ext"}, 2); err != nil {
		t.Error(err)
	}
	if _, err := db.CountDatabaseSQLRunFailuresFor(ctx, []string{"s"}, 3); err != nil {
		t.Error(err)
	}
	if _, err := db.DatabaseSQLChangesInDoubt(ctx, []string{"s"}); err != nil {
		t.Error(err)
	}
	if _, err := db.LatestStatusWebhookErrors(ctx, []string{"wh"}, 20); err != nil {
		t.Error(err)
	}
}
