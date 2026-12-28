package store

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"
)

// seedPruneDatabase creates the database whose backups a prune test counts.
func seedPruneDatabase(t *testing.T, db *DB, name string) {
	t.Helper()
	if err := db.SaveDesiredDatabase(context.Background(), DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
}

func seedBackupTarget(t *testing.T, db *DB) BackupTarget {
	t.Helper()
	target := newTestBackupTarget()
	if err := db.SaveBackupTarget(context.Background(), target); err != nil {
		t.Fatalf("SaveBackupTarget() error = %v", err)
	}
	return target
}

func TestStartAndFinishBackupHistory_Succeeded(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	if err := db.StartBackupHistory(ctx, BackupHistory{
		ID: "bkh_1", DatabaseName: "mydb", TargetID: target.ID,
		ObjectKey: "mydb/mydb-1.dump", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("StartBackupHistory() error = %v", err)
	}

	got := mustListOne(t, db, "mydb")
	if got.Status != BackupStatusRunning {
		t.Fatalf("status after Start = %q, want %q", got.Status, BackupStatusRunning)
	}

	if err := db.FinishBackupHistory(ctx, "bkh_1", BackupStatusSucceeded, 4096, "abc123checksum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatalf("FinishBackupHistory() error = %v", err)
	}

	got = mustListOne(t, db, "mydb")
	if got.Status != BackupStatusSucceeded {
		t.Errorf("status = %q, want %q", got.Status, BackupStatusSucceeded)
	}
	if got.SizeBytes != 4096 {
		t.Errorf("SizeBytes = %d, want 4096", got.SizeBytes)
	}
	if got.Error != "" {
		t.Errorf("Error = %q, want empty on success", got.Error)
	}
	if got.FinishedAt != "2026-08-14T00:01:00Z" {
		t.Errorf("FinishedAt = %q, want the value passed to Finish", got.FinishedAt)
	}
	if got.ChecksumSHA256 != "abc123checksum" {
		t.Errorf("ChecksumSHA256 = %q, want the value passed to Finish", got.ChecksumSHA256)
	}
}

func TestFinishBackupHistory_Failed_RecordsError(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	if err := db.StartBackupHistory(ctx, BackupHistory{
		ID: "bkh_1", DatabaseName: "mydb", TargetID: target.ID,
		ObjectKey: "mydb/mydb-1.dump", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("StartBackupHistory() error = %v", err)
	}

	if err := db.FinishBackupHistory(ctx, "bkh_1", BackupStatusFailed, 512, "", "upload: access denied", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatalf("FinishBackupHistory() error = %v", err)
	}

	got := mustListOne(t, db, "mydb")
	if got.Status != BackupStatusFailed {
		t.Errorf("Status = %q, want %q", got.Status, BackupStatusFailed)
	}
	if got.Error != "upload: access denied" {
		t.Errorf("Error = %q, want the failure reason", got.Error)
	}
}

func TestFinishBackupHistory_NotFound(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	err := db.FinishBackupHistory(ctx, "bkh_missing", BackupStatusSucceeded, 0, "", "", "2026-08-14T00:01:00Z")
	if !errors.Is(err, ErrBackupHistoryNotFound) {
		t.Fatalf("FinishBackupHistory() error = %v, want ErrBackupHistoryNotFound", err)
	}
}

func TestDeleteBackupHistory_RemovesRowRegardlessOfStatus(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	for _, status := range []string{BackupStatusRunning, BackupStatusSucceeded, BackupStatusFailed} {
		t.Run(status, func(t *testing.T) {
			id := "bkh_" + status
			if err := db.StartBackupHistory(ctx, BackupHistory{
				ID: id, DatabaseName: "mydb", TargetID: target.ID,
				ObjectKey: "mydb/mydb-1.dump", StartedAt: "2026-08-14T00:00:00Z",
			}); err != nil {
				t.Fatalf("StartBackupHistory() error = %v", err)
			}
			if status != BackupStatusRunning {
				if err := db.FinishBackupHistory(ctx, id, status, 0, "", "", "2026-08-14T00:01:00Z"); err != nil {
					t.Fatalf("FinishBackupHistory() error = %v", err)
				}
			}

			if err := db.DeleteBackupHistory(ctx, id); err != nil {
				t.Fatalf("DeleteBackupHistory() error = %v", err)
			}

			if _, err := db.GetBackupHistory(ctx, id); !errors.Is(err, ErrBackupHistoryNotFound) {
				t.Fatalf("GetBackupHistory() after delete error = %v, want ErrBackupHistoryNotFound", err)
			}
		})
	}
}

func TestDeleteBackupHistory_NotFound(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	err := db.DeleteBackupHistory(ctx, "bkh_missing")
	if !errors.Is(err, ErrBackupHistoryNotFound) {
		t.Fatalf("DeleteBackupHistory() error = %v, want ErrBackupHistoryNotFound", err)
	}
}

func TestListBackupHistory_NewestFirst_ScopedToDatabase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	for _, h := range []BackupHistory{
		{ID: "bkh_1", DatabaseName: "mydb", TargetID: target.ID, ObjectKey: "k1", StartedAt: "2026-08-14T00:00:00Z"},
		{ID: "bkh_2", DatabaseName: "mydb", TargetID: target.ID, ObjectKey: "k2", StartedAt: "2026-08-14T00:01:00Z"},
		{ID: "bkh_3", DatabaseName: "otherdb", TargetID: target.ID, ObjectKey: "k3", StartedAt: "2026-08-14T00:02:00Z"},
	} {
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatalf("StartBackupHistory(%s) error = %v", h.ID, err)
		}
	}

	got, err := db.ListBackupHistory(ctx, "mydb", 50, nil)
	if err != nil {
		t.Fatalf("ListBackupHistory() error = %v", err)
	}
	if len(got) != 2 || got[0].ID != "bkh_2" || got[1].ID != "bkh_1" {
		t.Fatalf("ListBackupHistory(mydb) = %+v, want [bkh_2, bkh_1] newest first, otherdb excluded", got)
	}
}

// TestPruneBackupHistory_KeepsNewestSucceeded is the direct exercise of
// this feature's own retention scope (see PruneBackupHistory's own doc
// comment for why this is deliberately narrow): five succeeded backups,
// keep 2, expect the two newest survive and the three oldest are gone.
func TestPruneBackupHistory_KeepsNewestSucceeded(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	seedPruneDatabase(t, db, "mydb")

	seedSucceeded := func(id, startedAt string) {
		t.Helper()
		if err := db.StartBackupHistory(ctx, BackupHistory{
			ID: id, DatabaseName: "mydb", TargetID: target.ID,
			ObjectKey: id, StartedAt: startedAt,
		}); err != nil {
			t.Fatalf("StartBackupHistory(%s) error = %v", id, err)
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", startedAt); err != nil {
			t.Fatalf("FinishBackupHistory(%s) error = %v", id, err)
		}
	}

	seedSucceeded("bkh_1", "2026-08-14T00:00:00Z")
	seedSucceeded("bkh_2", "2026-08-14T00:01:00Z")
	seedSucceeded("bkh_3", "2026-08-14T00:02:00Z")
	seedSucceeded("bkh_4", "2026-08-14T00:03:00Z")
	seedSucceeded("bkh_5", "2026-08-14T00:04:00Z")

	pruned, err := db.PruneBackupHistory(ctx, "mydb", 2, time.Time{})
	if err != nil {
		t.Fatalf("PruneBackupHistory() error = %v", err)
	}
	if len(pruned) != 3 {
		t.Errorf("pruned = %d, want 3", len(pruned))
	}

	got, err := db.ListBackupHistory(ctx, "mydb", 50, nil)
	if err != nil {
		t.Fatalf("ListBackupHistory() error = %v", err)
	}
	if len(got) != 2 || got[0].ID != "bkh_5" || got[1].ID != "bkh_4" {
		t.Fatalf("ListBackupHistory(mydb) after prune = %+v, want [bkh_5, bkh_4] (2 newest)", got)
	}
}

// TestPruneBackupHistory_ReturnsPrunedTargetAndObjectKey proves the new
// return shape carries the actually-deleted rows' TargetID/ObjectKey,
// not just a count: internal/backup.Scheduler needs both to delete the
// matching object from the target bucket after a store-level prune.
func TestPruneBackupHistory_ReturnsPrunedTargetAndObjectKey(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	seedPruneDatabase(t, db, "mydb")

	seedSucceeded := func(id, objectKey, startedAt string) {
		t.Helper()
		if err := db.StartBackupHistory(ctx, BackupHistory{
			ID: id, DatabaseName: "mydb", TargetID: target.ID,
			ObjectKey: objectKey, StartedAt: startedAt,
		}); err != nil {
			t.Fatalf("StartBackupHistory(%s) error = %v", id, err)
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", startedAt); err != nil {
			t.Fatalf("FinishBackupHistory(%s) error = %v", id, err)
		}
	}

	seedSucceeded("bkh_1", "mydb/mydb-1.dump", "2026-08-14T00:00:00Z")
	seedSucceeded("bkh_2", "mydb/mydb-2.dump", "2026-08-14T00:01:00Z")

	pruned, err := db.PruneBackupHistory(ctx, "mydb", 1, time.Time{})
	if err != nil {
		t.Fatalf("PruneBackupHistory() error = %v", err)
	}
	if len(pruned) != 1 {
		t.Fatalf("pruned = %+v, want 1 row", pruned)
	}
	if pruned[0].TargetID != target.ID || pruned[0].ObjectKey != "mydb/mydb-1.dump" {
		t.Errorf("pruned[0] = %+v, want TargetID=%q ObjectKey=%q", pruned[0], target.ID, "mydb/mydb-1.dump")
	}
}

// TestPruneBackupHistory_NeverTouchesFailedOrRunning: a retain count
// bounds successful backups only, per PruneBackupHistory's own doc
// comment; a failed attempt and one still in flight both keep their
// diagnostic value regardless of how many successful backups exist.
func TestPruneBackupHistory_NeverTouchesFailedOrRunning(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	seedPruneDatabase(t, db, "mydb")

	seed := func(id, status, startedAt string) {
		t.Helper()
		if err := db.StartBackupHistory(ctx, BackupHistory{
			ID: id, DatabaseName: "mydb", TargetID: target.ID,
			ObjectKey: id, StartedAt: startedAt,
		}); err != nil {
			t.Fatalf("StartBackupHistory(%s) error = %v", id, err)
		}
		if status != BackupStatusRunning {
			if err := db.FinishBackupHistory(ctx, id, status, 1, "", "", startedAt); err != nil {
				t.Fatalf("FinishBackupHistory(%s) error = %v", id, err)
			}
		}
	}

	seed("bkh_ok1", BackupStatusSucceeded, "2026-08-14T00:00:00Z")
	seed("bkh_ok2", BackupStatusSucceeded, "2026-08-14T00:01:00Z")
	seed("bkh_failed", BackupStatusFailed, "2026-08-14T00:02:00Z")
	seed("bkh_running", BackupStatusRunning, "2026-08-14T00:03:00Z")

	pruned, err := db.PruneBackupHistory(ctx, "mydb", 1, time.Time{})
	if err != nil {
		t.Fatalf("PruneBackupHistory() error = %v", err)
	}
	if len(pruned) != 1 {
		t.Errorf("pruned = %d, want 1 (only the older succeeded row)", len(pruned))
	}

	got, err := db.ListBackupHistory(ctx, "mydb", 50, nil)
	if err != nil {
		t.Fatalf("ListBackupHistory() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("ListBackupHistory(mydb) after prune = %+v, want 3 rows (failed + running + 1 succeeded)", got)
	}
	for _, h := range got {
		if h.ID == "bkh_ok1" {
			t.Errorf("bkh_ok1 (older succeeded) should have been pruned, still present: %+v", h)
		}
	}
}

// TestPruneBackupHistory_ZeroOrNegativeKeepDeletesNothing: BackupRetain
// 0 means "keep everything," the meaning migrations/0023's own doc
// comment establishes for a database that never opted into retention.
func TestPruneBackupHistory_ZeroOrNegativeKeepDeletesNothing(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	seedPruneDatabase(t, db, "mydb")

	if err := db.StartBackupHistory(ctx, BackupHistory{
		ID: "bkh_1", DatabaseName: "mydb", TargetID: target.ID,
		ObjectKey: "k1", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("StartBackupHistory() error = %v", err)
	}
	if err := db.FinishBackupHistory(ctx, "bkh_1", BackupStatusSucceeded, 1, "", "", "2026-08-14T00:00:00Z"); err != nil {
		t.Fatalf("FinishBackupHistory() error = %v", err)
	}

	for _, keep := range []int{0, -1} {
		pruned, err := db.PruneBackupHistory(ctx, "mydb", keep, time.Time{})
		if err != nil {
			t.Fatalf("PruneBackupHistory(keep=%d) error = %v", keep, err)
		}
		if len(pruned) != 0 {
			t.Errorf("PruneBackupHistory(keep=%d) pruned = %d, want 0", keep, len(pruned))
		}
	}

	got, err := db.ListBackupHistory(ctx, "mydb", 50, nil)
	if err != nil {
		t.Fatalf("ListBackupHistory() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("ListBackupHistory(mydb) = %+v, want the 1 seeded row untouched", got)
	}
}

// TestPruneBackupHistory_RetentionDimensions is table-driven over the
// count and age retention dimensions: count only, age only, both set
// together (a row can violate one, the other, both, or neither), and
// neither set. Five succeeded backups spaced one day apart, dates
// 2026-08-10 through 2026-08-14.
func TestPruneBackupHistory_RetentionDimensions(t *testing.T) {
	dates := []string{
		"2026-08-10T00:00:00Z",
		"2026-08-11T00:00:00Z",
		"2026-08-12T00:00:00Z",
		"2026-08-13T00:00:00Z",
		"2026-08-14T00:00:00Z",
	}
	ids := []string{"bkh_1", "bkh_2", "bkh_3", "bkh_4", "bkh_5"}

	tests := []struct {
		name       string
		keep       int
		olderThan  time.Time
		wantRemain []string
	}{
		{
			name:       "neither set keeps everything",
			keep:       0,
			olderThan:  time.Time{},
			wantRemain: ids,
		},
		{
			name:       "count only keeps newest N",
			keep:       2,
			olderThan:  time.Time{},
			wantRemain: []string{"bkh_4", "bkh_5"},
		},
		{
			name:       "age only keeps everything at or after the cutoff",
			keep:       0,
			olderThan:  time.Date(2026, 8, 12, 0, 0, 0, 0, time.UTC),
			wantRemain: []string{"bkh_3", "bkh_4", "bkh_5"},
		},
		{
			// keep=4 alone would keep bkh_2..bkh_5; the age cutoff then
			// also removes bkh_2 and bkh_3 despite both surviving the
			// count limit, proving a row is pruned if it violates
			// *either* limit, not only the one that already caught it.
			name:       "both set prunes anything violating either limit",
			keep:       4,
			olderThan:  time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC),
			wantRemain: []string{"bkh_4", "bkh_5"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openTestDB(t)
			ctx := context.Background()
			target := seedBackupTarget(t, db)
			seedPruneDatabase(t, db, "mydb")

			for i, id := range ids {
				if err := db.StartBackupHistory(ctx, BackupHistory{
					ID: id, DatabaseName: "mydb", TargetID: target.ID,
					ObjectKey: id, StartedAt: dates[i],
				}); err != nil {
					t.Fatalf("StartBackupHistory(%s) error = %v", id, err)
				}
				if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", dates[i]); err != nil {
					t.Fatalf("FinishBackupHistory(%s) error = %v", id, err)
				}
			}

			if _, err := db.PruneBackupHistory(ctx, "mydb", tt.keep, tt.olderThan); err != nil {
				t.Fatalf("PruneBackupHistory() error = %v", err)
			}

			got, err := db.ListBackupHistory(ctx, "mydb", 50, nil)
			if err != nil {
				t.Fatalf("ListBackupHistory() error = %v", err)
			}
			gotIDs := make(map[string]bool, len(got))
			for _, h := range got {
				gotIDs[h.ID] = true
			}
			if len(got) != len(tt.wantRemain) {
				t.Fatalf("remaining rows = %+v, want %v", got, tt.wantRemain)
			}
			for _, id := range tt.wantRemain {
				if !gotIDs[id] {
					t.Errorf("%s should have survived pruning, remaining = %+v", id, got)
				}
			}
		})
	}
}

// TestListBackupHistory_Pagination is table-driven over limit/before
// combinations against one fixed, deterministic seed of five rows, the
// same "seed once, assert many shapes" structure
// TestPruneBackupHistory_NeverTouchesFailedOrRunning already uses in this
// file.
func TestListBackupHistory_Pagination(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	for i, id := range []string{"bkh_1", "bkh_2", "bkh_3", "bkh_4", "bkh_5"} {
		startedAt := time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if err := db.StartBackupHistory(ctx, BackupHistory{
			ID: id, DatabaseName: "mydb", TargetID: target.ID,
			ObjectKey: id, StartedAt: startedAt,
		}); err != nil {
			t.Fatalf("StartBackupHistory(%s) error = %v", id, err)
		}
	}

	before3 := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		limit  int
		before *time.Time
		want   []string
	}{
		{name: "default limit returns newest first", limit: 50, before: nil, want: []string{"bkh_5", "bkh_4", "bkh_3", "bkh_2", "bkh_1"}},
		{name: "limit caps the page", limit: 2, before: nil, want: []string{"bkh_5", "bkh_4"}},
		{name: "before excludes rows at or after cursor", limit: 50, before: &before3, want: []string{"bkh_2", "bkh_1"}},
		{name: "limit and before combine", limit: 1, before: &before3, want: []string{"bkh_2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := db.ListBackupHistory(ctx, "mydb", tt.limit, tt.before)
			if err != nil {
				t.Fatalf("ListBackupHistory() error = %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("ListBackupHistory() = %d rows, want %d: %+v", len(got), len(tt.want), got)
			}
			for i, id := range tt.want {
				if got[i].ID != id {
					t.Errorf("row %d ID = %q, want %q", i, got[i].ID, id)
				}
			}
		})
	}
}

// TestListAllBackupHistory_AcrossResourceKindsAndPagination seeds one
// database-kind and one volume-kind row and confirms ListAllBackupHistory
// returns both, newest first, correctly discriminated by ResourceKind,
// with the same cursor pagination ListBackupHistory itself already has.
func TestListAllBackupHistory_AcrossResourceKindsAndPagination(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	if err := db.StartBackupHistory(ctx, BackupHistory{
		ID: "bkh_db", DatabaseName: "mydb", TargetID: target.ID,
		ObjectKey: "mydb/k1", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatalf("StartBackupHistory(bkh_db) error = %v", err)
	}
	if err := db.StartBackupHistory(ctx, BackupHistory{
		ID: "bkh_vol", ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "web/data/k1", StartedAt: "2026-08-14T00:01:00Z",
	}); err != nil {
		t.Fatalf("StartBackupHistory(bkh_vol) error = %v", err)
	}

	got, err := db.ListAllBackupHistory(ctx, 50, nil)
	if err != nil {
		t.Fatalf("ListAllBackupHistory() error = %v", err)
	}
	if len(got) != 2 || got[0].ID != "bkh_vol" || got[1].ID != "bkh_db" {
		t.Fatalf("ListAllBackupHistory() = %+v, want [bkh_vol, bkh_db] newest first", got)
	}
	if got[0].ResourceKind != BackupResourceKindVolume || got[0].ServiceName != "web" || got[0].VolumeName != "data" {
		t.Errorf("volume row = %+v, want ResourceKind=volume ServiceName=web VolumeName=data", got[0])
	}
	if got[1].ResourceKind != BackupResourceKindDatabase || got[1].DatabaseName != "mydb" {
		t.Errorf("database row = %+v, want ResourceKind=database DatabaseName=mydb", got[1])
	}

	before := time.Date(2026, 8, 14, 0, 1, 0, 0, time.UTC)
	got, err = db.ListAllBackupHistory(ctx, 50, &before)
	if err != nil {
		t.Fatalf("ListAllBackupHistory() with before error = %v", err)
	}
	if len(got) != 1 || got[0].ID != "bkh_db" {
		t.Fatalf("ListAllBackupHistory() with before = %+v, want [bkh_db]", got)
	}

	got, err = db.ListAllBackupHistory(ctx, 1, nil)
	if err != nil {
		t.Fatalf("ListAllBackupHistory() with limit error = %v", err)
	}
	if len(got) != 1 || got[0].ID != "bkh_vol" {
		t.Fatalf("ListAllBackupHistory() with limit=1 = %+v, want [bkh_vol]", got)
	}
}

func mustListOne(t *testing.T, db *DB, databaseName string) BackupHistory {
	t.Helper()
	got, err := db.ListBackupHistory(context.Background(), databaseName, 50, nil)
	if err != nil {
		t.Fatalf("ListBackupHistory(%q) error = %v", databaseName, err)
	}
	if len(got) != 1 {
		t.Fatalf("ListBackupHistory(%q) = %+v, want exactly 1 row", databaseName, got)
	}
	return got[0]
}

func TestDeleteBackupHistory_DependentsVerificationCascadesRestoreBlocks(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	for _, id := range []string{"bkh_v", "bkh_r"} {
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, DatabaseName: "mydb", TargetID: target.ID, ObjectKey: "mydb/x.dump", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
			t.Fatalf("StartBackupHistory() error = %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO backup_verification (id, backup_history_id, status, started_at) VALUES ('bkv_1', 'bkh_v', 'passed', '2026-08-14T00:02:00Z')`); err != nil {
		t.Fatalf("seed verification: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO restore_history (id, database_name, backup_history_id, status, started_at) VALUES ('rst_1', 'mydb', 'bkh_r', 'succeeded', '2026-08-14T00:03:00Z')`); err != nil {
		t.Fatalf("seed restore: %v", err)
	}

	if err := db.DeleteBackupHistory(ctx, "bkh_v"); err != nil {
		t.Fatalf("delete verified backup error = %v, want nil", err)
	}
	if err := db.DeleteBackupHistory(ctx, "bkh_r"); !errors.Is(err, ErrBackupInUse) {
		t.Fatalf("delete restored backup error = %v, want ErrBackupInUse", err)
	}
	if _, err := db.GetBackupHistory(ctx, "bkh_r"); err != nil {
		t.Fatalf("restored backup row must survive: %v", err)
	}
}

func TestPruneHandlesVerifiedAndRestoredBackups(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, restore string
		row           BackupHistory
		prune         func(*DB) ([]PrunedBackup, error)
	}{
		{"database", `INSERT INTO clone_restores (id, source_database_name, new_database_name, backup_history_id, status, started_at) VALUES ('r', 'mydb', 'copy', 'restored', 'succeeded', '2026-08-05T00:00:00Z')`,
			BackupHistory{DatabaseName: "mydb"},
			func(db *DB) ([]PrunedBackup, error) { return db.PruneBackupHistory(ctx, "mydb", 1, time.Time{}) }},
		{"volume", `INSERT INTO volume_clone_restores (id, source_service_name, source_volume_name, new_volume_name, backup_history_id, status, started_at) VALUES ('r', 'web', 'data', 'copy', 'restored', 'succeeded', '2026-08-05T00:00:00Z')`,
			BackupHistory{ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data"},
			func(db *DB) ([]PrunedBackup, error) {
				return db.PruneServiceVolumeBackupHistory(ctx, "web", "data", 1, time.Time{})
			}},
		{"short-interval copies", `INSERT INTO restore_history (id, database_name, resource_kind, service_name, volume_name, backup_history_id, status, started_at) VALUES ('r', '', 'volume', 'web', 'data', 'restored', 'succeeded', '2026-08-05T00:00:00Z')`,
			BackupHistory{ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", ObjectKey: ContinuousCopyMarker},
			func(db *DB) ([]PrunedBackup, error) { return db.PruneContinuousVolumeBackups(ctx, "web", "data", 1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			target := seedBackupTarget(t, db)
			seedPruneDatabase(t, db, "mydb")
			prefix := tc.row.ObjectKey
			for i, id := range []string{"plain", "restored", "verified", "newest"} {
				h := tc.row
				h.ID, h.TargetID, h.ObjectKey = id, target.ID, prefix+id
				h.StartedAt = time.Date(2026, 8, 1+i, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
				if err := db.StartBackupHistory(ctx, h); err != nil {
					t.Fatal(err)
				}
				if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", h.StartedAt); err != nil {
					t.Fatal(err)
				}
			}
			for _, id := range []string{"restored", "verified"} {
				if err := db.StartBackupVerification(ctx, BackupVerification{ID: "v-" + id, BackupHistoryID: id, StartedAt: "2026-08-05T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.ExecContext(ctx, tc.restore); err != nil {
				t.Fatal(err)
			}

			pruned, err := tc.prune(db)
			if err != nil {
				t.Fatalf("prune error = %v", err)
			}
			keys := map[string]bool{}
			for _, p := range pruned {
				keys[p.ObjectKey] = true
			}
			if len(pruned) != 2 || !keys[prefix+"plain"] || !keys[prefix+"verified"] {
				t.Fatalf("pruned = %+v, want plain and verified only", pruned)
			}
			for _, id := range []string{"restored", "newest"} {
				if _, err := db.GetBackupHistory(ctx, id); err != nil {
					t.Errorf("backup %q must stay: %v", id, err)
				}
			}
			var verifications int
			if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_verification`).Scan(&verifications); err != nil || verifications != 1 {
				t.Errorf("verifications = %d, %v, want only the one of the kept backup", verifications, err)
			}
		})
	}
}

func TestPruneKeepsReferencedBackupsUntilTheReferenceEnds(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	target := seedBackupTarget(t, db)
	seedPruneDatabase(t, db, "mydb")
	ids := []string{"point", "snapshot", "upgrade", "deleted-point", "gone-project", "gone-app", "past-upgrade", "newest"}
	for i, id := range ids {
		at := time.Date(2026, 8, 1+i, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, DatabaseName: "mydb", TargetID: target.ID, ObjectKey: id, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", at); err != nil {
			t.Fatal(err)
		}
		if err := db.StartBackupVerification(ctx, BackupVerification{ID: "v-" + id, BackupHistoryID: id, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO projects (id, name) VALUES ('prj', 'Shop')`,
		`INSERT INTO project_restore_points (id, project_id, status, created_at) VALUES ('rp', 'prj', 'ready', ''), ('rp-gone', 'prj-gone', 'ready', '')`,
		`INSERT INTO project_restore_point_items (point_id, kind, name, backup_history_id, status) VALUES
			('rp', 'database', 'mydb', 'point', 'succeeded'), ('rp-deleted', 'database', 'mydb', 'deleted-point', 'succeeded'), ('rp-gone', 'database', 'mydb', 'gone-project', 'succeeded')`,
		`INSERT INTO deploy_db_snapshots (id, app, database_name, backup_history_id, status, created_at) VALUES
			('s1', 'web', 'mydb', 'snapshot', 'succeeded', ''), ('s2', 'gone', 'mydb', 'gone-app', 'succeeded', '')`,
		`INSERT INTO db_upgrade_runs (id, database_name, engine, from_version, to_version, kind, source, state, backup_id, created_at) VALUES
			('u1', 'mydb', 'postgres', '15', '16', 'major', 'manual', 'succeeded', 'past-upgrade', '2026-08-01T00:00:00Z'),
			('u2', 'mydb', 'postgres', '16', '17', 'major', 'manual', 'failed', 'upgrade', '2026-08-02T00:00:00Z')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	want := map[string]string{"point": BackupKeptReferenced, "snapshot": BackupKeptReferenced, "upgrade": BackupKeptReferenced}
	kept, err := db.KeptBackups(ctx, ids)
	if err != nil || !maps.Equal(kept, want) {
		t.Fatalf("kept = %v, %v, want %v", kept, err, want)
	}
	rows, err := db.ListBackupObjectRows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.KeptFor != want[r.Key] {
			t.Errorf("the plan keeps %s for %q, want %q", r.Key, r.KeptFor, want[r.Key])
		}
	}
	pruned, err := db.PruneBackupHistory(ctx, "mydb", 1, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 4 {
		t.Errorf("pruned = %+v, want the four whose reference ended", pruned)
	}
	for _, id := range []string{"point", "snapshot", "upgrade", "newest"} {
		if _, err := db.GetBackupHistory(ctx, id); err != nil {
			t.Errorf("backup %q must stay: %v", id, err)
		}
	}
}
