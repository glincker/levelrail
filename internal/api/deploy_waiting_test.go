package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

type heldLoad struct{ active []build.ActiveBuild }

func (heldLoad) Load() []build.NodeLoad        { return nil }
func (h heldLoad) Active() []build.ActiveBuild { return h.active }

func TestDeployWaitingIsSupersededAndNotPolledTwice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt, db, _ := newTimelineRouter(t)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "att_wait", ServiceName: "web", Image: "web:abc", CommitSHA: "abc", Source: store.DeployAttemptSourcePoll,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if pending, err := rt.pendingCommit(ctx, "web", "abc"); err != nil || !pending {
		t.Fatalf("pendingCommit() = %v, %v", pending, err)
	}

	rt.supersedeWaiting(ctx, "web", "att_new", "")
	if got, _ := db.GetDeployAttempt(ctx, "att_wait"); got.Status != store.DeployAttemptStatusRunning {
		t.Fatalf("a build that is not waiting was superseded: %q", got.Status)
	}

	rt.buildLoad = heldLoad{[]build.ActiveBuild{{App: "web", Tag: "web:abc", Phase: build.ActiveHeld, WaitReason: "waiting: host under memory pressure"}}}
	a, _ := db.GetDeployAttempt(ctx, "att_wait")
	if b, ok := rt.buildWaiting(*a); !ok || b.WaitReason == "" {
		t.Fatalf("buildWaiting() = %+v, %v", b, ok)
	}
	rt.supersedeWaiting(ctx, "web", "att_new", "")
	if got, _ := db.GetDeployAttempt(ctx, "att_wait"); got.Status != store.DeployAttemptStatusSuperseded {
		t.Fatalf("status = %q, want superseded", got.Status)
	}
}
