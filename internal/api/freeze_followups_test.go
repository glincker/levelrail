package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestLockedGatedDeployRefusalHasReason(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	lockInstance(t, rt, loginTestSession(t, rt, db))
	held, msg := rt.holdIfFrozen(context.Background(), "web", deploy.HeldRequest{Kind: deploy.HeldKindGit}, "web:abc", store.DeployAttemptSourceWebhook)
	if !held || !strings.HasPrefix(msg, "refused:") || strings.HasPrefix(msg, freezeCheckFailedPrefix) {
		t.Fatalf("lock message = %v %q", held, msg)
	}
	if got := gatedRefusalReason(msg); !strings.Contains(got, "emergency lock") {
		t.Fatalf("reason = %q", got)
	}
	if got := gatedRefusalReason(freezeCheckFailedPrefix + " x"); !strings.Contains(got, "could not be checked") {
		t.Fatalf("reason = %q", got)
	}
}

func TestDeletedReleaseTagFailsInsteadOfDeferring(t *testing.T) {
	e := newPinnedHoldEnv(t, strings.Repeat("4", 40))
	prev := resolveReleaseTagSHA
	t.Cleanup(func() { resolveReleaseTagSHA = prev })
	req := deploy.HeldRequest{Kind: deploy.HeldKindGit, CheckoutRef: "refs/tags/v1", RequestedByType: "system", RequestedBy: "system"}
	a := store.DeployAttempt{ServiceName: "web"}
	resolveReleaseTagSHA = func(context.Context, string, string, string) (string, error) {
		return "", errors.New("list refs: network down")
	}
	if err := e.rt.parkFreezeReleaseIfProtected(context.Background(), a, req); !errors.Is(err, deploy.ErrDeferred) {
		t.Fatalf("transient error = %v, want deferred", err)
	}
	resolveReleaseTagSHA = func(context.Context, string, string, string) (string, error) {
		return "", errReleaseTagNotFound
	}
	err := e.rt.parkFreezeReleaseIfProtected(context.Background(), a, req)
	if err == nil || errors.Is(err, deploy.ErrDeferred) || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("deleted tag = %v, want a plain error", err)
	}
}

func TestQueuedDeployRecordsUnreadableFreezeOnce(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	rt.deployAttempts = db
	id, err := rt.saveQueuedDeploy(ctx, store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}, store.DeployAttemptSourceWebhook, "web:1", deploy.HeldRequest{Kind: deploy.HeldKindGit})
	if err != nil {
		t.Fatal(err)
	}
	rt.deploySafety = brokenFreezeStore{db}
	for range 2 {
		queued, _ := db.ListQueuedDeployAttempts(ctx)
		if len(queued) != 1 || !rt.queuedFrozen(ctx, queued[0]) {
			t.Fatalf("queued = %+v", queued)
		}
	}
	got, err := db.GetDeployAttempt(ctx, id)
	if err != nil || got.Status != store.DeployAttemptStatusQueued || got.Reason != queuedFreezeUnreadableReason {
		t.Fatalf("attempt = %+v, %v", got, err)
	}
}
