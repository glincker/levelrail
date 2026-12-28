package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestBackupCoverageReportsAttachedApps(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	seedServiceWithVolume(t, db)
	ctx := context.Background()
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web", &store.DatabaseAttachment{DatabaseName: "pg", EnvVar: "DATABASE_URL"}); err != nil {
		t.Fatal(err)
	}
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/coverage", "")
	var got backupCoverageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("status %d: %v", rec.Code, err)
	}
	databases := 0
	for _, r := range got.Resources {
		if r.Kind == store.BackupResourceKindDatabase {
			databases++
		}
		if r.Kind == store.BackupResourceKindDatabase && !slices.Equal(r.ProofApps, []string{"web"}) {
			t.Errorf("proof apps = %v", r.ProofApps)
		}
	}
	if databases != 1 {
		t.Errorf("database rows = %d", databases)
	}
}

func TestCoverageProofState(t *testing.T) {
	now := time.Now()
	local := map[string]bool{"disk": true}
	row := func(target string) backup.CoverageRow {
		return backup.CoverageRow{Health: &backup.ResourceHealth{TargetID: target}}
	}
	for name, tc := range map[string]struct {
		row  backup.CoverageRow
		want string
	}{
		"no health":   {backup.CoverageRow{}, proofNever},
		"off server":  {row("s3"), proofNever},
		"same server": {row("disk"), proofLocalOnly},
	} {
		if got := coverageProofState(tc.row, local, now, time.Hour); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
