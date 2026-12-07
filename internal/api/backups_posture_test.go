package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestPostureAndRunbookRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/backups/posture"},
		{http.MethodGet, "/api/v1/control-plane/runbook"},
	})
}

func TestBackupPosture_EmptyFleet(t *testing.T) {
	rt, _, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/posture", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got backupPostureResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Summary.Total != 0 || len(got.Resources) != 0 {
		t.Fatalf("empty fleet reported %+v", got.Summary)
	}
}

func TestBackupPosture_MeasuresBackupAgeAndDrill(t *testing.T) {
	at := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	p := &fakeBackupProtection{health: []backup.ResourceHealth{{
		Kind: store.BackupResourceKindDatabase, ResourceName: "pg", Schedule: "0 3 * * *", TargetID: "t1",
		LastBackup:          &backup.HealthBackup{ID: "b1", At: at, Status: store.BackupStatusSucceeded, SizeBytes: 1000},
		LastVerifiedRestore: &backup.DrillSummary{ID: "d1", At: at, Status: store.DrillStatusPassed, DurationMS: 120000, Bytes: 1000},
	}}}
	rt, db, cookie := newCoverageRouter(t, p, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "t1", Name: "t", Provider: store.BackupProviderAWS, Region: "r", Bucket: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupSchedule(context.Background(), "pg", "t1", "0 3 * * *", 7, 30); err != nil {
		t.Fatal(err)
	}
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/backups/posture", "")
	var got backupPostureResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Resources) != 1 {
		t.Fatalf("body = %s err %v", rec.Body.String(), err)
	}
	r := got.Resources[0]
	if r.RPOSeconds == nil || *r.RPOSeconds < 3*3600 || r.RTOSeconds == nil || *r.RTOSeconds != 120 {
		t.Fatalf("row = %+v", r)
	}
	if got.RestoreBytesPerSecond <= 0 {
		t.Fatalf("throughput = %v", got.RestoreBytesPerSecond)
	}
}

func TestBackupPostureAndRunbook_ScopedToCaller(t *testing.T) {
	rt, db, _ := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "hidden-db")
	seedDatabaseForCoverage(t, db, "open-db")
	user := storeUserWithAbilitiesForTest(t, db, "scoped@example.com", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-db", "Deny", AbilityRead, "database:hidden-db", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, rt, user.ID)

	for _, path := range []string{"/api/v1/backups/posture", "/api/v1/control-plane/runbook"} {
		rec := do(t, rt, cookie, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", path, rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, "hidden-db") || !strings.Contains(body, "open-db") {
			t.Errorf("%s not scoped to the caller: %s", path, body)
		}
	}
}

func TestDRRunbook_EmptyFleetAndNoSecrets(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	rec := do(t, rt, cookie, http.MethodGet, "/api/v1/control-plane/runbook?format=markdown", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "# Disaster recovery runbook") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	secret := "not-a-real-" + "value-for-leak-check"
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "web", Image: "levelrail/thesvg:abc1234",
		Env:     map[string]string{"DATABASE_PASSWORD": secret, "API_TOKEN": secret},
		Volumes: []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}},
	}); err != nil {
		t.Fatal(err)
	}
	seedDatabaseForCoverage(t, db, "pg")
	rec = do(t, rt, cookie, http.MethodGet, "/api/v1/control-plane/runbook", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "web") {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	for _, leak := range []string{secret, "DATABASE_PASSWORD", "API_TOKEN"} {
		if strings.Contains(body, leak) {
			t.Errorf("runbook leaks %q", leak)
		}
	}
}
