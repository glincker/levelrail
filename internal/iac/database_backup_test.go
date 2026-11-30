package iac

import (
	"context"
	"strings"
	"testing"
)

const backupDoc = `version: 1
kind: Database
metadata: {name: main-db}
spec:
  engine: postgres
  version: "16"
  backup: {target: offsite, schedule: "0 3 * * *", retain: 7}
`

// backupFake adds a target list and the schedule route to the shared fake.
func backupFake() *fakeCP {
	f := newFake()
	f.route("GET", `/api/v1/backup-targets`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{{"id": "t1", "name": "offsite"}}, nil
	})
	f.route("PUT", `/api/v1/databases/([^/]+)/backup-schedule`, func(m []string, b map[string]any) (any, error) {
		db := f.dbs[m[1]]
		db["backup_target_id"], db["backup_schedule"], db["backup_retain"] = b["target_id"], b["schedule"], b["retain"]
		return db, nil
	})
	return f
}

func TestDatabaseBackupPlanApplyAndIdempotent(t *testing.T) {
	f := backupFake()
	p := planFor(t, f, backupDoc, Options{})
	if p.Summary.Create != 1 || p.Summary.Error != 0 {
		t.Fatalf("plan = %+v", p.Summary)
	}
	paths := ""
	for _, fc := range p.Changes[0].Fields {
		paths += fc.Path + " "
	}
	if !strings.Contains(paths, "backup.schedule") || !strings.Contains(paths, "backup.target") {
		t.Fatalf("plan lacks the schedule: %s", paths)
	}
	if out := applyAll(t, f, backupDoc, Options{}); !out.OK() {
		t.Fatalf("apply = %+v", out)
	}
	if f.dbs["main-db"]["backup_schedule"] != "0 3 * * *" || f.dbs["main-db"]["backup_target_id"] != "t1" {
		t.Fatalf("schedule not stored: %v", f.dbs["main-db"])
	}
	if again := planFor(t, f, backupDoc, Options{}); again.Pending() {
		t.Fatalf("not idempotent: %+v", again.Changes)
	}
}

func TestDatabaseBackupChangeIsUpdate(t *testing.T) {
	f := backupFake()
	applyAll(t, f, backupDoc, Options{})
	changed := strings.Replace(backupDoc, "0 3 * * *", "0 4 * * *", 1)
	p := planFor(t, f, changed, Options{})
	if p.Summary.Update != 1 || len(p.Changes[0].Fields) != 1 || p.Changes[0].Fields[0].Path != "backup.schedule" {
		t.Fatalf("plan = %+v", p.Changes)
	}
}

func TestDatabaseBackupUnknownTargetIsPlanError(t *testing.T) {
	f := backupFake()
	p := planFor(t, f, strings.Replace(backupDoc, "offsite", "ghost", 1), Options{})
	if p.Summary.Error != 1 || !strings.Contains(p.Changes[0].Reason, "ghost") {
		t.Fatalf("plan = %+v", p.Changes)
	}
}

func TestDatabaseBackupInvalidScheduleIsBuildIssue(t *testing.T) {
	docs, _ := ParseDocuments([]Source{{Name: "d.yaml", Data: []byte(strings.Replace(backupDoc, "0 3 * * *", "not cron", 1))}})
	if _, issues := Build(docs, Options{}); len(issues) == 0 {
		t.Fatal("expected an issue for the schedule")
	}
}

func TestDatabaseBackupExportRoundTrip(t *testing.T) {
	f := backupFake()
	applyAll(t, f, backupDoc, Options{})
	res, err := Export(context.Background(), f, ExportOptions{IncludeEnvValues: true})
	if err != nil {
		t.Fatal(err)
	}
	joined := res.Join()
	if !strings.Contains(joined, "target: offsite") || !strings.Contains(joined, "schedule: 0 3 * * *") {
		t.Fatalf("export lacks the schedule:\n%s", joined)
	}
}
