package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestStackSyncHeldApplierCannotApprove(t *testing.T) {
	rt, db, cookie, approver := approvalFixture(t)
	users, err := db.ListUsers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	me := ""
	for _, u := range users {
		if u.Email != "approver@example.test" {
			me = u.ID
		}
	}
	if me == "" || len(users) != 2 {
		t.Fatalf("users = %+v", users)
	}
	ctx := withHeldRequester(t.Context(), stackCaller{kind: store.PrincipalTypeUser, id: me, userID: me})
	out, err := rt.stackSyncApply(ctx, syncApplyRec(t, db, false), syncFiles(stackTestDocs("ghcr.io/acme/web:1.0.0")), strings.Repeat("a", 40))
	if err != nil || !out.PendingApproval {
		t.Fatalf("held apply = %+v %v", out, err)
	}
	if code := iacCall(t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/stacks/shop-prod/revisions/1/approve", ""), nil); code != http.StatusForbidden {
		t.Fatalf("applier approving = %d, want 403", code)
	}
	if code := tokenPost(t, rt, approver, "/api/v1/stacks/shop-prod/revisions/1/approve", "", nil); code != http.StatusOK {
		t.Fatalf("second person approving = %d", code)
	}
}

func TestStackSyncReplayOfFailedApplyIsNotSuccess(t *testing.T) {
	rt, db, _ := stackFixture(t)
	rec := syncApplyRec(t, db, false)
	commit := strings.Repeat("b", 40)
	files := syncFiles(stackTestDocs("ghcr.io/acme/web:1.2.3"))
	if _, err := db.AppendStackRevision(t.Context(), store.NewStackRevision{StackID: rec.StackID, Status: store.StackRevFailed,
		PlanHash: "h", PlanJSON: []byte("{}"), IdempotencyKey: "sync-" + commit, Actor: stackSyncActorPrefix + "shop-prod"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if out, err := rt.stackSyncApply(t.Context(), rec, files, commit); err == nil {
		t.Fatalf("replay of a failed revision reported %+v", out)
	}
	ctx := withHeldRequester(t.Context(), stackCaller{kind: store.PrincipalTypeUser, id: "u1", userID: "u1"})
	out, err := rt.stackSyncApply(ctx, rec, files, commit)
	if err != nil || out.Revision != 2 {
		t.Fatalf("held retry = %+v %v", out, err)
	}
	if _, err := db.GetDesiredService(t.Context(), "web"); err != nil {
		t.Fatalf("held retry did not apply: %v", err)
	}
}
