package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func protectApplyFixture(t *testing.T) (*Router, *store.DB, *fakeBackupProtection, *http.Cookie) {
	t.Helper()
	fake := &fakeBackupProtection{}
	rt, db, cookie := newCoverageRouter(t, fake, &fakeOrphanedVolumeManager{})
	seedDatabaseForCoverage(t, db, "pg")
	seedServiceWithVolume(t, db)
	seedVolumeBackup(t, db, "bkh_1", store.BackupStatusSucceeded)
	if err := db.SaveBackupTarget(context.Background(), store.BackupTarget{ID: "bt_remote", Name: "remote", Provider: store.BackupProviderCustom, Endpoint: "https://s3.example.test", Region: "r", Bucket: "b", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	fake.health = []backup.ResourceHealth{{Kind: store.BackupResourceKindVolume, AppName: "web", ResourceName: "data", TargetID: "bkt_test1", LastBackup: &backup.HealthBackup{ID: "bkh_1", At: "2026-08-14T00:00:00Z", TargetID: "bt_remote"}}}
	return rt, db, fake, cookie
}

func TestBackupProtectApply_SchedulesAndDrills(t *testing.T) {
	rt, db, fake, cookie := protectApplyFixture(t)
	rec := do(t, rt, cookie, http.MethodPost, "/api/v1/backups/protect", `{"target_id":"bt_remote"}`)
	var rep backupProtectReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	got := protectStatuses(rep.Items)
	if !rep.Applied || got["schedule:created"] != 2 || got["drill:created"] != 1 || len(fake.drillCalls) != 1 {
		t.Fatalf("items = %+v, drills = %v", rep.Items, fake.drillCalls)
	}
	d, err := db.GetDesiredDatabase(context.Background(), "pg")
	if err != nil || d.BackupTargetID != "bt_remote" || d.BackupSchedule == "" {
		t.Fatalf("database schedule = %+v, %v", d, err)
	}
}

func TestBackupProtectApply_LimitedCallerDeniedPerItem(t *testing.T) {
	rt, db, fake, _ := protectApplyFixture(t)
	const token = "protect-readonly"
	seedBoundTestToken(t, db, "tok_ro", token, AbilityRead, AbilityDeploy)
	rec := protectDo(t, rt, token, http.MethodPost, "/api/v1/backups/protect", `{"target_id":"bt_remote"}`)
	var rep backupProtectReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rec.Code != http.StatusOK || len(rep.Items) == 0 {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body)
	}
	for _, it := range rep.Items {
		if it.Status != protectStatusDenied || it.Reason == "" {
			t.Errorf("item = %+v, want denied", it)
		}
	}
	if d, err := db.GetDesiredDatabase(context.Background(), "pg"); err != nil || d.BackupSchedule != "" || len(fake.drillCalls) != 0 {
		t.Errorf("limited caller changed state: %+v, %v, drills %v", d, err, fake.drillCalls)
	}
}

func TestStartedDrillID(t *testing.T) {
	if startedDrillID([]byte(`{"id":"bkd_1","backup_id":"b"}`)) != "bkd_1" || startedDrillID([]byte(`{"approval_id":"ap_1"}`)) != "" {
		t.Fatal("drill and held responses are confused")
	}
}
