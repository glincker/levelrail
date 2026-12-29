package backup

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Every size is a different power of two, so equal byte sums mean the same backups were chosen.
func TestStorageRetentionPlanMatchesTheRealPrune(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	day := func(ago int) string { return now.AddDate(0, 0, -ago).Add(-time.Hour).Format(time.RFC3339) }
	ages := []int{0, 1, 2, 3, 6, 8, 9, 13, 15, 21, 28, 40}

	for _, rule := range []struct{ keep, days int }{{3, 0}, {100, 10}, {3, 10}, {8, 5}, {1, 1}} {
		t.Run(fmt.Sprintf("keep %d days %d", rule.keep, rule.days), func(t *testing.T) {
			t.Parallel()
			db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			targets := []string{"t1", "t2"}
			for _, id := range targets {
				must(db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: store.BackupProviderAWS, Bucket: id, CreatedAt: day(90)}))
			}
			must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}))
			must(db.SaveApp(ctx, store.App{ID: "shop", Name: "shop"}))
			must(db.SaveDesiredService(ctx, store.DesiredService{Name: "shop-db", AppID: "shop", Image: "postgres:17"}))
			size := int64(1)
			add := func(h store.BackupHistory) {
				t.Helper()
				must(db.StartBackupHistory(ctx, h))
				must(db.FinishBackupHistory(ctx, h.ID, store.BackupStatusSucceeded, size, "", "", h.StartedAt))
				size *= 2
			}
			for i, ago := range ages {
				id, target := fmt.Sprintf("%02d", i), targets[i%2]
				add(store.BackupHistory{ID: "db" + id, DatabaseName: "pg", TargetID: target, ObjectKey: "db" + id, StartedAt: day(ago)})
				for _, volume := range []string{"plain", "weekly"} {
					add(store.BackupHistory{ID: volume + id, ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: volume,
						TargetID: target, ObjectKey: volume + id, StartedAt: day(ago)})
				}
				run := store.ComposeServiceBackupRun{ID: "run" + id, App: "shop", Service: "db", TargetID: target, ObjectKey: "run" + id, StartedAt: day(ago)}
				must(db.StartComposeServiceBackupRun(ctx, run))
				must(db.FinishComposeServiceBackupRun(ctx, run.ID, store.BackupStatusSucceeded, size, "", "", run.StartedAt))
				size *= 2
			}
			must(db.SetBackupPinned(ctx, "db10", true))
			must(db.SetBackupPinned(ctx, "weekly09", true))
			must(db.SetVolumeBackupPolicy(ctx, store.VolumeBackupPolicy{ServiceName: "web", VolumeName: "weekly", RetainDaily: 2, RetainWeekly: 3, RetainMonthly: 2}))

			must(db.StartBackupVerification(ctx, store.BackupVerification{ID: "v1", BackupHistoryID: "db09", StartedAt: day(1)}))
			must(db.StartBackupVerification(ctx, store.BackupVerification{ID: "v2", BackupHistoryID: "weekly04", StartedAt: day(1)}))
			must(db.StartCloneRestore(ctx, store.CloneRestore{ID: "r1", SourceDatabaseName: "pg", NewDatabaseName: "pg2", BackupHistoryID: "db11", StartedAt: day(1)}))
			must(db.StartRestoreHistory(ctx, store.RestoreHistory{ID: "r2", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "plain", BackupHistoryID: "plain11", StartedAt: day(1)}))
			// The volume policy no longer wants weekly03, the count or age rule no longer wants weekly11.
			for _, id := range []string{"weekly03", "weekly11"} {
				must(db.StartVolumeCloneRestore(ctx, store.VolumeCloneRestore{ID: "r-" + id, SourceServiceName: "web", SourceVolumeName: "weekly", NewVolumeName: "copy", BackupHistoryID: id, StartedAt: day(1)}))
			}

			must(db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}))
			_, err = db.ExecContext(ctx, `INSERT INTO deploy_db_snapshots (id, app, database_name, backup_history_id, status, created_at) VALUES ('s', 'web', 'pg', 'db07', 'succeeded', ?)`, day(13))
			must(err)

			before, err := db.ListBackupObjectRows(ctx)
			must(err)
			policies, err := VolumeRetentionPolicies(ctx, db, before)
			must(err)
			plans := map[string]StorageRetentionPlan{}
			for _, target := range targets {
				plans[target] = PlanStorageRetention(before, policies, target, rule.keep, rule.days, now)
			}

			restored := map[string]int{"pg": 1, "web/plain": 1, "web/weekly": 2}
			for _, res := range plans["t2"].Resources {
				if res.Stays[StaysRestored] != restored[res.Resource] {
					t.Errorf("%s: %d kept because they were restored, want %d", res.Resource, res.Stays[StaysRestored], restored[res.Resource])
				}
				if want := map[string]int{"pg": 1}[res.Resource]; res.Stays[StaysReferenced] != want {
					t.Errorf("%s: %d kept for a deploy snapshot, want %d", res.Resource, res.Stays[StaysReferenced], want)
				}
			}

			deleter := &fakeDeleter{}
			s := &Scheduler{Runner: &fakeScheduledRunner{}, Deleter: deleter, GFS: db, Policies: db, Now: func() time.Time { return now }}
			keep, olderThan, ok := s.retentionRule(ctx, rule.keep, rule.days)
			if !ok {
				t.Fatal("the rule is not active")
			}
			_, err = db.PruneBackupHistory(ctx, "pg", keep, olderThan)
			must(err)
			for _, volume := range []string{"plain", "weekly"} {
				s.pruneGFS(ctx, store.ServiceVolumeBackupConfig{ServiceName: "web", VolumeName: volume})
				_, err = db.PruneServiceVolumeBackupHistory(ctx, "web", volume, keep, olderThan)
				must(err)
			}
			_, err = db.PruneComposeServiceBackupRuns(ctx, "shop", "db", keep, olderThan)
			must(err)

			for _, c := range deleter.calls {
				if c.key == "weekly03" || c.key == "weekly11" {
					t.Errorf("the object of restored backup %s was deleted", c.key)
				}
			}

			after, err := db.ListBackupObjectRows(ctx)
			must(err)
			for _, target := range targets {
				gone := map[string]int64{}
				for _, r := range before {
					if r.TargetID == target {
						gone[r.Resource] += r.SizeBytes
					}
				}
				for _, r := range after {
					if r.TargetID == target {
						gone[r.Resource] -= r.SizeBytes
					}
				}
				if len(plans[target].Resources) != len(gone) {
					t.Fatalf("%s: plan covers %d resources, want %d", target, len(plans[target].Resources), len(gone))
				}
				for _, res := range plans[target].Resources {
					if res.FreedBytes != gone[res.Resource] {
						t.Errorf("%s %s: plan removes set %b, the prune removed %b", target, res.Resource, res.FreedBytes, gone[res.Resource])
					}
				}
			}
		})
	}
}
