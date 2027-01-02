package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/recoveryproof"
	"github.com/glincker/levelrail/internal/store"
)

func TestResourceProofState(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	week := 168 * time.Hour
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	pass := func(d time.Duration) *backup.DrillSummary {
		return &backup.DrillSummary{At: at(d), Status: store.DrillStatusPassed}
	}
	cases := []struct {
		name string
		h    *backup.ResourceHealth
		want string
	}{
		{"no row", nil, proofNever},
		{"backup but no drill", &backup.ResourceHealth{LastBackup: &backup.HealthBackup{ID: "bh_1"}}, proofNever},
		{"fresh pass", &backup.ResourceHealth{LastVerifiedRestore: pass(time.Hour), LastDrill: pass(time.Hour)}, proofProven},
		{"old pass", &backup.ResourceHealth{LastVerifiedRestore: pass(10 * 24 * time.Hour), LastDrill: pass(10 * 24 * time.Hour)}, proofStale},
		{"failed after pass", &backup.ResourceHealth{LastVerifiedRestore: pass(48 * time.Hour), LastDrill: &backup.DrillSummary{At: at(time.Hour), Status: store.DrillStatusFailed}}, proofFailing},
		{"failed before pass", &backup.ResourceHealth{LastVerifiedRestore: pass(time.Hour), LastDrill: pass(time.Hour)}, proofProven},
	}
	for _, tc := range cases {
		if got := resourceProofState(tc.h, now, week).State; got != tc.want {
			t.Errorf("%s: state = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRollUpRestoreProof(t *testing.T) {
	if got := rollUpRestoreProof("a", nil, 168); got.State != proofNone || got.Total != 0 {
		t.Fatalf("no data = %+v", got)
	}
	res := []restoreProofResource{
		{Name: "a", State: proofProven, LastPassedAt: "2026-12-12T10:00:00Z"},
		{Name: "b", State: proofNever},
	}
	got := rollUpRestoreProof("app", res, 168)
	if got.State != proofNever || got.Proven != 1 || got.Total != 2 || got.LastProvenAt != "" {
		t.Fatalf("mixed = %+v", got)
	}
	res[1] = restoreProofResource{Name: "b", State: proofProven, LastPassedAt: "2026-12-11T10:00:00Z"}
	got = rollUpRestoreProof("app", res, 168)
	if got.State != proofProven || got.Proven != 2 || got.LastProvenAt != "2026-12-11T10:00:00Z" {
		t.Fatalf("all proven = %+v", got)
	}
}

func TestDeployPolicyRequiresProvenRestore(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	fake := &fakeBackupProtection{}
	rt.backupProtection = fake
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "data-app", Image: "nginx:1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: "app-data-app-vol", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"require_proven_restore":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`)); rec.Code >= http.StatusBadRequest {
		t.Fatalf("no data app = %d %s", rec.Code, rec.Body)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/data-app/deploys", `{"image":"nginx:2"}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("never drilled = %d %s", rec.Code, rec.Body)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	fake.health = []backup.ResourceHealth{{Kind: store.BackupResourceKindVolume, AppName: "data-app", ResourceName: "vol",
		LastBackup:          &backup.HealthBackup{ID: "bh_1"},
		LastVerifiedRestore: &backup.DrillSummary{At: now, Status: store.DrillStatusPassed},
		LastDrill:           &backup.DrillSummary{At: now, Status: store.DrillStatusPassed}}}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/data-app/deploys", `{"image":"nginx:2"}`)); rec.Code >= http.StatusBadRequest {
		t.Fatalf("proven = %d %s", rec.Code, rec.Body)
	}

	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/data-app/restore-proof", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("proof = %d %s", rec.Code, rec.Body)
	}
	var out restoreProofResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.State != proofProven || out.Proven != 1 || out.Total != 1 || out.Resources[0].LatestBackupID != "bh_1" {
		t.Fatalf("proof body = %+v", out)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/missing/restore-proof", "")); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d", rec.Code)
	}
}

func TestRestoreProofLocalOnlyIsNotNever(t *testing.T) {
	res := []restoreProofResource{{Kind: "volume", Name: "data", State: proofLocalOnly, LatestBackupID: "bh_1"}}
	got := rollUpRestoreProof("a", res, 168)
	if got.State != proofNone || !got.LocalOnly || got.Total != 0 {
		t.Fatalf("local only roll up = %+v", got)
	}
	res = append(res, restoreProofResource{Kind: "database", Name: "db", State: proofNever})
	got = rollUpRestoreProof("a", res, 168)
	if got.State != proofNever || got.LocalOnly || got.Total != 1 {
		t.Fatalf("mixed roll up = %+v", got)
	}
}

func TestApplyAppProofLeavesUnmeasuredEmpty(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour).Format(time.RFC3339)
	rec := recoveryproof.Records{
		Backups: []store.BackupHistory{{ID: "bh_1", ResourceKind: store.BackupResourceKindDatabase, DatabaseName: "db", Status: store.BackupStatusSucceeded, StartedAt: at}},
		Drills: []store.BackupDrill{{ID: "bkd_1", BackupHistoryID: "bh_1", ResourceKind: store.BackupResourceKindDatabase, DatabaseName: "db",
			Status: store.DrillStatusPassed, RestoreOK: true, DurationMS: 4200, StartedAt: at, FinishedAt: at}},
	}
	out := restoreProofResponse{App: "a", State: proofNever, Resources: []restoreProofResource{
		{Kind: store.BackupResourceKindDatabase, Name: "db", State: proofProven},
		{Kind: store.BackupResourceKindVolume, Name: "data", State: proofNever},
	}}
	components := []recoveryproof.Resource{{Kind: store.BackupResourceKindDatabase, Name: "db"}, {Kind: store.BackupResourceKindVolume, App: "a", Name: "data"}}
	applyAppProof(&out, recoveryproof.EvaluateApp("a", components, rec, recoveryproof.DefaultThresholds(), now))
	db, vol := out.Resources[0], out.Resources[1]
	if db.RecoveryMS != 4200 || db.DataWindowSeconds == nil || *db.DataWindowSeconds != 3600 {
		t.Fatalf("drilled resource = %+v", db)
	}
	if vol.RecoveryMS != 0 || vol.DataWindowSeconds != nil {
		t.Fatalf("undrilled resource = %+v", vol)
	}
	if out.RecoveryMS != 0 || out.DataWindowSeconds != nil || out.State != proofNever {
		t.Fatalf("roll up = %+v", out)
	}
}
