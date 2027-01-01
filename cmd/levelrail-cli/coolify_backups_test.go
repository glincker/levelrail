package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
)

func coolifyBackupPlan(t *testing.T, storages map[string]coolifyS3Storage, enable bool) *backupImport {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/databases/db-1/backups" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `[{"frequency":"daily","enabled":true,"save_s3":true,"s3_storage_uuid":"s3-main","s3_bucket":"acme-backups"}]`)
	}))
	t.Cleanup(srv.Close)
	return planCoolifyBackups(context.Background(), NewCoolifyClient(srv.URL, "tok"),
		[]platformimport.Database{{SourceID: "db-1", Name: "shop-db", Engine: "postgres"}}, storages,
		backupPlanOptions{EnableSchedules: enable, Limit: 50, CheckEndpoint: func(string) error { return nil }}, io.Discard)
}

func TestMigrateCoolifyBackupsCreatesTargetAndSchedule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s3.json")
	if err := os.WriteFile(path, []byte(`{"s3-main":{"endpoint":"https://s3.example.com","region":"eu-1","access_key_id":"fixture-access","secret_access_key":"`+fixtureSecret+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	storages, err := readCoolifyS3Storages(path)
	if err != nil {
		t.Fatal(err)
	}
	imp := coolifyBackupPlan(t, storages, false)
	imp.FinishPlan(true)
	imp.Creds = coolifyS3Credentials(storages)

	api := &fakeBackupAPI{}
	applyBackupImport(context.Background(), newFakeBackupAPI(t, api), imp, nil)

	if len(api.created) != 1 || api.created[0].Bucket != "acme-backups" || api.created[0].SecretAccessKey != fixtureSecret {
		t.Fatalf("created %d targets, want one acme-backups target with its key", len(api.created))
	}
	if api.schedules["shop-db"].TargetID != "bt-new" || !api.paused["shop-db"] {
		t.Errorf("schedule = %+v paused = %v, want bound to bt-new and paused", api.schedules["shop-db"], api.paused["shop-db"])
	}
	var out strings.Builder
	printBackupImport(&out, imp)
	if strings.Contains(out.String(), fixtureSecret) || strings.Contains(out.String(), "fixture-access") {
		t.Error("keys appear in the printed report")
	}
}

func TestMigrateCoolifyBackupsWithoutKeysNeedsReview(t *testing.T) {
	imp := coolifyBackupPlan(t, nil, true)
	imp.FinishPlan(false)
	api := &fakeBackupAPI{}
	applyBackupImport(context.Background(), newFakeBackupAPI(t, api), imp, nil)

	if len(api.created) != 0 || len(api.schedules) != 0 {
		t.Fatalf("created %d targets and %d schedules, want none", len(api.created), len(api.schedules))
	}
	if len(imp.Targets) != 1 || imp.Targets[0].State != backupReview || !strings.Contains(imp.Targets[0].Detail, "--s3-storages") {
		t.Errorf("targets = %+v, want one review with a hint", imp.Targets)
	}
}
