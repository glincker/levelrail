package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestRiskyApprovals_DeleteRefusedForRecreatedApp(t *testing.T) {
	rt, db := newTestRouter(t)
	requester := loginTestSession(t, rt, db)
	seedSecondApprovalFixture(t, rt, db)
	ctx := context.Background()

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, requester, http.MethodDelete, "/api/v1/apps/web", ""))
	var res deployTriggerResult
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.PendingApproval == nil {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/other:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}

	approver := storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, approver.ID)
	grantApprovalStepUp(t, rt, cookie, "web")
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+res.PendingApproval.ID+"/approve", ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("approve = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if _, err := db.GetDesiredService(ctx, "web"); err != nil {
		t.Fatalf("the new app must survive: %v", err)
	}
}

func TestApprovalTarget_HeldReplayRefusedForRecreatedApp(t *testing.T) {
	rt, db, _ := riskyWebRouter(t)
	ctx := context.Background()
	env, err := db.GetEnvironment(ctx, "env_prod")
	if err != nil {
		t.Fatal(err)
	}
	id, err := rt.HoldForApproval(ctx, env, "web", "levelrail/web:2", store.DeployAttemptSourceCompose,
		deploy.HeldRequest{Kind: deploy.HeldKindCompose}, SystemApprovalActor)
	if err != nil {
		t.Fatal(err)
	}
	a, err := db.GetDeployApproval(ctx, id)
	if err != nil || a.HeldState == "" {
		t.Fatalf("hold must record its target: %+v, %v", a, err)
	}
	if err := rt.checkApprovalTarget(ctx, a); err != nil {
		t.Fatalf("unchanged app refused: %v", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/other:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := rt.checkApprovalTarget(ctx, a); err == nil {
		t.Fatal("recreated app accepted")
	}
}
