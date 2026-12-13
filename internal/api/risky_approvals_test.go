package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

func TestRiskyApprovals_DeleteWaitsForSecondAdmin(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	ctx := context.Background()
	if err := db.SetEnvironmentProtected(ctx, "env_prod", false); err != nil {
		t.Fatal(err)
	}
	// Off by default: no gate, so the setting is what turns it on.
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyApprovalsRiskyProjects, json.RawMessage(`["proj_1"]`), "test"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodDelete, "/api/v1/apps/web", ""))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("app must survive until approved: %v", err)
	}
	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, approver.ID), http.MethodPost, "/api/v1/deploy-approvals/"+res.PendingApproval.ID+"/approve", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err == nil {
		t.Fatal("approved delete must remove the app")
	}
}
