package store

import (
	"context"
	"errors"
	"testing"
)

func TestRestoreVerificationVolumeRoundTrip(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveBackupTarget(ctx, BackupTarget{ID: "tgt1", Name: "t", Provider: BackupProviderCustom, Endpoint: "https://s3.example.com", Region: "garage", Bucket: "b", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, BackupHistory{ID: "bkh", ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: "tgt1", ObjectKey: "k", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	for _, h := range []RestoreHistory{
		{ID: "rsh_vol", ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", BackupHistoryID: "bkh", StartedAt: "2026-08-14T00:00:00Z"},
		{ID: "rsh_db", DatabaseName: "pg1", BackupHistoryID: "bkh", StartedAt: "2026-08-14T00:00:00Z"},
	} {
		if err := db.StartRestoreHistory(ctx, h); err != nil {
			t.Fatalf("seed restore history: %v", err)
		}
	}
	vol := RestoreVerification{RestoreHistoryID: "rsh_vol", Verdict: RestoreVerdictPass, ChecksumState: RestoreChecksumUnchecked, TableCount: -1, RowEstimate: -1,
		Kind: RestoreKindVolume, FileCount: 3, TotalBytes: 42, NotInspected: false, CreatedAt: "2026-08-14T00:01:00Z"}
	if err := db.SaveRestoreVerification(ctx, vol); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetRestoreVerificationByID(ctx, "rsh_vol")
	if err != nil || got != vol {
		t.Fatalf("volume round trip = %+v, %v, want %+v", got, err, vol)
	}
	if scoped, err := db.GetVolumeRestoreVerification(ctx, "web", "data", "rsh_vol"); err != nil || scoped != vol {
		t.Fatalf("scoped read = %+v, %v", scoped, err)
	}
	if _, err := db.GetVolumeRestoreVerification(ctx, "web", "other", "rsh_vol"); !errors.Is(err, ErrRestoreVerificationNotFound) {
		t.Fatalf("other volume err = %v, want not found", err)
	}

	// A row written before migration 3912 has no new values: it reads back as a database report.
	if _, err := db.ExecContext(ctx, `INSERT INTO restore_verifications (restore_history_id, verdict, reason, checksum_state, table_count, row_estimate, duration_ms, created_at)
		VALUES ('rsh_db', 'pass', '', 'matched', 4, 90, 10, '2026-08-14T00:02:00Z')`); err != nil {
		t.Fatal(err)
	}
	old, err := db.GetRestoreVerificationByID(ctx, "rsh_db")
	if err != nil || old.Kind != RestoreKindDatabase || old.TableCount != 4 || old.NotInspected {
		t.Fatalf("old row = %+v, %v", old, err)
	}
}
