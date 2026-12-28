package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestReleaseGroupProtectedRunWaitsAndCancelWithdraws(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, nil)
	ctx := context.Background()
	seedProtectedDeployFixture(t, db)
	if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "shop", Apps: []string{"web"}, HealthTimeoutSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs", `{"images":{"web":"levelrail/web:2"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	var run store.ReleaseGroupRun
	for deadline := time.Now().Add(5 * time.Second); run.Status != deploy.GroupRunWaiting; time.Sleep(10 * time.Millisecond) {
		runs, err := db.ListReleaseGroupRuns(ctx, "shop", 1)
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("run = %+v, %v", runs, err)
		}
		run = runs[0]
	}
	pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 || pending[0].BatchID != run.ID {
		t.Fatalf("approvals = %+v, %v", pending, err)
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("starter approving = %d %s", rec.Code, rec.Body.String())
	}
	if rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/shop/runs/"+run.ID+"/cancel", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if left, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); err != nil || len(left) != 0 {
		t.Fatalf("approvals after cancel = %+v, %v", left, err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "levelrail/web:1" {
		t.Fatalf("image changed: %+v, %v", svc, err)
	}
}
