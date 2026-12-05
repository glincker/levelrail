package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestReapDeploys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt, db, _ := newTimelineRouter(t)
	start := time.Now()
	saveAttempt(t, db, "att_lost", store.DeployAttemptStatusRunning)
	saveAttempt(t, db, "att_owned", store.DeployAttemptStatusRunning)
	defer rt.ownAttempt("att_owned")()
	status := func(id string) string {
		a, err := db.GetDeployAttempt(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.Status
	}

	rt.ReapDeploys(ctx, start)
	if status("att_lost") != store.DeployAttemptStatusRunning {
		t.Fatal("reaped before the grace passed")
	}
	rt.ReapDeploys(ctx, start.Add(5*time.Minute))
	if status("att_lost") != store.DeployAttemptStatusFailed || status("att_owned") != store.DeployAttemptStatusRunning {
		t.Fatalf("lost = %s, owned = %s", status("att_lost"), status("att_owned"))
	}
	rt.ReapDeploys(ctx, start.Add(3*time.Hour))
	got, _ := db.GetDeployAttempt(ctx, "att_owned")
	if got.Status != store.DeployAttemptStatusFailed || got.Reason != store.DeployReasonStalled {
		t.Fatalf("overdue = %s %q", got.Status, got.Reason)
	}
}
