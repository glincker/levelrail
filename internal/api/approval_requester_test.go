package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// A freeze-held deploy whose requester lost deploy access meanwhile is failed at release, not run or parked.
func TestFreezeReleaseFailsWhenRequesterLostAccess(t *testing.T) {
	rt, db, _ := freezeHeldGitRouter(t)
	ctx := context.Background()
	u := storeUserWithAbilitiesForTest(t, db, "lost@example.com", []string{AbilityRead, AbilityDeploy})
	hold := withGitDeployActor(ctx, ApprovalActor{Type: store.PrincipalTypeUser, ID: u.ID, Name: "Lost"})
	if msg, err := rt.triggerGitDeploy(hold, "web", "main", store.DeployAttemptSourceManual); err != nil || !strings.HasPrefix(msg, "held:") {
		t.Fatalf("triggerGitDeploy() = %q, %v; want held", msg, err)
	}
	if err := db.UpdateUserAbilities(ctx, u.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	if _, err := freezeReleaser(rt, db).ReleaseDue(ctx); err != nil {
		t.Fatalf("ReleaseDue() = %v", err)
	}
	if pending, _ := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web"); len(pending) != 0 {
		t.Fatalf("pending approvals = %d, want none", len(pending))
	}
	failed := false
	for _, a := range heldAttempts(t, db) {
		if a.Status == store.DeployAttemptStatusFailed && strings.Contains(a.Reason, "no longer has deploy access") {
			failed = true
		}
	}
	if !failed {
		t.Fatalf("attempts = %+v, want one failed for lost access", heldAttempts(t, db))
	}
}

// An approval whose requester lost deploy access is refused with a clear reason and nothing deploys.
func TestApprovalReleaseRefusedWhenRequesterLostAccess(t *testing.T) {
	rt, db, _, approver := newProtectedSafetyRouter(t, nil)
	ctx := context.Background()
	u := storeUserWithAbilitiesForTest(t, db, "req@example.com", []string{AbilityRead, AbilityDeploy})
	reqCookie := sessionCookieForTest(t, rt, u.ID)
	id := pendingApprovalID(t, rt, reqCookie, `{"image":"levelrail/web:2","confirm":true}`)
	if err := db.UpdateUserAbilities(ctx, u.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+id+"/approve", ""))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no longer has deploy access") {
		t.Fatalf("approve = %d %s, want 409 with reason", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); svc.Image != "levelrail/web:1" {
		t.Fatalf("image changed to %q", svc.Image)
	}
}
