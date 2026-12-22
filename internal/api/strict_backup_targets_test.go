package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func strictTeamBackupFixture(t *testing.T) (*teamFixture, *fakeBackupRunner) {
	t.Helper()
	f := newTeamFixture(t)
	runner := newFakeBackupRunner()
	f.rt.backupRunner = runner
	ctx := context.Background()
	for _, id := range []string{"bt_own", "bt_other"} {
		bindingsMust(t, f.db.SaveBackupTarget(ctx, store.BackupTarget{ID: id, Name: id, Provider: "aws", Bucket: "x", CreatedAt: "2026-01-01T00:00:00Z"}))
	}
	bindingsMust(t, f.db.SetDatabaseBackupSchedule(ctx, dbA, "bt_own", "0 3 * * *", 3, 0))
	_, err := f.rt.runtimeSettings.Set(ctx, runtimesettings.KeyOrgsStrictIsolation, json.RawMessage("true"), "test")
	bindingsMust(t, err)
	return f, runner
}

func TestStrictIsolationRefusesUnassignedBackupTarget(t *testing.T) {
	t.Parallel()
	f, _ := strictTeamBackupFixture(t)
	mem := &memSecrets{}
	f.rt.backupSecrets = mem
	ctx := context.Background()
	bindingsMust(t, mem.SetValue(ctx, "cloud-account/own", store.NodeProviderTokenEnvKey, `{"access_key_id":"A","secret_access_key":"S"}`))
	bindingsMust(t, f.db.CreateCloudAccount(ctx, store.CloudAccount{ID: "own", Provider: "aws", DisplayName: "own", CredentialRef: "cloud-account/own", TeamID: store.DefaultTeamID}))
	// A default team member reaches the instance wide create route that other teams are already refused on.
	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}
	u, err := f.rt.createLocalUserInTeam(ctx, "member@instance.test", "", teamMatrixPassword, abilities, store.DefaultTeamID, store.TeamRoleAdmin)
	bindingsMust(t, err)
	borrow := `{"name":"n","provider":"aws","region":"us-east-1","bucket":"b1","use_connection":"cloudaccount:own"}`
	if rec := provReq(f.rt, sessionCookieForTest(t, f.rt, u.ID), t, http.MethodPost, "/api/v1/backup-targets", borrow); rec.Code != http.StatusNotFound {
		t.Errorf("borrowed connection = %d %s, want 404", rec.Code, rec.Body.String())
	}

	rec := provReq(f.rt, f.cookies[store.TeamRoleOwner], t, http.MethodPost, "/api/v1/databases/"+dbA+"/backups", `{"target_id":"bt_other"}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unassigned target = %d %s, want 404", rec.Code, rec.Body.String())
	}
}

func TestStrictIsolationAllowsOwnAssignedBackupTarget(t *testing.T) {
	t.Parallel()
	f, runner := strictTeamBackupFixture(t)
	rec := provReq(f.rt, f.cookies[store.TeamRoleOwner], t, http.MethodPost, "/api/v1/databases/"+dbA+"/backups", `{"target_id":"bt_own"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("backup = %d %s, want 202", rec.Code, rec.Body.String())
	}
	if call := runner.awaitCall(t); call.targetID != "bt_own" || call.databaseName != dbA {
		t.Fatalf("run = %+v", call)
	}
}
