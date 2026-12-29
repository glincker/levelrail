package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

func seedRehearsalDrill(t *testing.T, db *store.DB, id, backupID string, restored bool, at time.Time) {
	t.Helper()
	ctx := context.Background()
	stamp := at.UTC().Format(time.RFC3339)
	d := store.BackupDrill{ID: id, BackupHistoryID: backupID, ResourceKind: store.BackupResourceKindDatabase,
		DatabaseName: "main", TargetID: "tgt", StartedAt: stamp}
	if err := db.StartBackupDrill(ctx, d); err != nil {
		t.Fatal(err)
	}
	d.Status, d.Stage, d.FinishedAt, d.RestoreOK = store.DrillStatusFailed, "restore", stamp, restored
	if restored {
		d.Status = store.DrillStatusPassed
	}
	if err := db.FinishBackupDrill(ctx, d); err != nil {
		t.Fatal(err)
	}
}

func TestRehearsalRuleJudgesTheNewestDrill(t *testing.T) {
	rt, db, _, _, _ := newBackupRehearsalRouter(t)
	rt.backupProtectionStore = db
	ctx := context.Background()
	svc, err := rt.apps.GetDesiredService(ctx, rehearsalApp(t))
	if err != nil {
		t.Fatal(err)
	}
	set := policy.Set{policy.RuleRequireRehearsal: {Mode: policy.ModeEnforce}}
	blocked := func() bool {
		return len(policy.Blocking(policy.Evaluate(set, rt.subjectWithBackup(ctx, set, *svc)))) > 0
	}
	if !blocked() {
		t.Fatal("never rehearsed must block")
	}
	now := time.Now().Add(time.Minute)
	seedRehearsalBackup(t, db, "b1", store.BackupStatusSucceeded, now)
	seedRehearsalDrill(t, db, "d1", "b1", true, now)
	if blocked() {
		t.Fatal("a recent passed restore must pass")
	}
	seedRehearsalDrill(t, db, "d2", "b1", false, now.Add(time.Minute))
	if !blocked() {
		t.Fatal("a newer failed drill must block")
	}
	rt.backupProtectionStore = nil
	st := rt.rehearsalState(ctx, *svc, now)
	if !strings.Contains(st.Unknown, "not available") || !blocked() {
		t.Fatalf("unknown must block: %+v", st)
	}
	if rt.backupState(ctx, policy.Set{}, *svc) != nil {
		t.Fatal("an off rule must not read anything")
	}
}

func TestDeployPolicyRequireRehearsalRefusesDeploy(t *testing.T) {
	rt, db, _, _, cookie := newBackupRehearsalRouter(t)
	rt.backupProtectionStore = db
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"require_rehearsal":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/deploys", `{"image":"nginx:2"}`))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), policy.CodeRehearsalRequired) {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body)
	}
}
