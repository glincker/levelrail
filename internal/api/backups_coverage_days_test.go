package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedRun(t *testing.T, db *store.DB, id, targetID string, h store.BackupHistory, at time.Time, status string) {
	t.Helper()
	ctx := context.Background()
	h.ID, h.TargetID, h.ObjectKey, h.StartedAt = id, targetID, "k/"+id, at.UTC().Format(time.RFC3339)
	if err := db.StartBackupHistory(ctx, h); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE backup_history SET status = ?, finished_at = ? WHERE id = ?`, status, h.StartedAt, id); err != nil {
		t.Fatal(err)
	}
}

func coverageDaysRows(t *testing.T, rt *Router, cookie *http.Cookie, query string) map[string]coverageRowResource {
	t.Helper()
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/coverage"+query, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backupCoverageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	out := map[string]coverageRowResource{}
	for _, r := range got.Resources {
		out[r.Name] = r
	}
	return out
}

func TestBackupCoverage_DaysPerResource(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	seedServiceWithVolume(t, db)
	now := time.Now().UTC()
	target := seedBackupTargetForAPI(t, db).ID
	seedRun(t, db, "d1", target, store.BackupHistory{DatabaseName: "pg"}, now, store.BackupStatusSucceeded)
	seedRun(t, db, "v1", target, store.BackupHistory{ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data"}, now, store.BackupStatusFailed)

	rows := coverageDaysRows(t, rt, cookie, "?days=14&timezone=UTC")
	pg, data := rows["pg"], rows["data"]
	if len(pg.Days) != 14 || len(data.Days) != 14 {
		t.Fatalf("days = %d and %d, want 14", len(pg.Days), len(data.Days))
	}
	if pg.Days[13].Succeeded != 1 || pg.Days[13].Failed != 0 || data.Days[13].Failed != 1 || data.Days[13].Succeeded != 0 {
		t.Fatalf("today: pg = %+v, data = %+v", pg.Days[13], data.Days[13])
	}
	if pg.Engine != store.EnginePostgres || data.Engine != "" {
		t.Fatalf("engine: pg = %q, data = %q", pg.Engine, data.Engine)
	}

	if plain := coverageDaysRows(t, rt, cookie, ""); plain["pg"].Days != nil {
		t.Fatalf("days sent without being asked for: %+v", plain["pg"].Days)
	}
}

func TestBackupCoverage_DaysRefusesBadInput(t *testing.T) {
	rt, _, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	for _, q := range []string{"?days=0", "?days=31", "?days=abc", "?days=7&timezone=Nowhere/City"} {
		if rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/coverage"+q, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", q, rec.Code)
		}
	}
}

type failingDayRuns struct{ BackupHistoryStore }

func (failingDayRuns) ListBackupHistorySince(context.Context, []string, []string, time.Time, int) ([]store.BackupHistory, error) {
	return nil, errors.New("boom")
}

func TestBackupCoverage_DaysStoreFailure(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	rt.backupHistory = failingDayRuns{db}
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/coverage?days=7", "")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// A capped query must not show older days as "no run".
func TestTrimDaysToScanned(t *testing.T) {
	days := []store.BackupDay{{Date: "2027-01-01"}, {Date: "2027-01-02"}, {Date: "2027-01-03"}}
	got := trimDaysAfter(days, "2027-01-02")
	if len(got) != 1 || got[0].Date != "2027-01-03" {
		t.Fatalf("got %+v", got)
	}
	if got := trimDaysAfter(days, ""); len(got) != 3 {
		t.Fatalf("uncapped got %+v", got)
	}
}
