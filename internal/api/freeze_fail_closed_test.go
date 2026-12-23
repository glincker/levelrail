package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// brokenFreezeStore reads every freeze window as a lookup error.
type brokenFreezeStore struct{ *store.DB }

func (brokenFreezeStore) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, errors.New("freeze store down")
}

func TestImageAutoUpdate_UnreadableFreezeDoesNotDeploy(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1@" + oldDigest, Port: 80}); err != nil {
		t.Fatal(err)
	}
	rt.deploySafety = brokenFreezeStore{db}
	got, err := rt.CheckImageUpdate(ctx, "web")
	if err != nil || got == imageUpdateRedeployed {
		t.Fatalf("result = %q, %v; want a skip", got, err)
	}
	after, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if docker.ImageDigestOf(after.Image) != oldDigest {
		t.Errorf("image moved to %q despite unreadable freeze", after.Image)
	}
}

func TestDeployQueue_UnreadableFreezeKeepsItemQueued(t *testing.T) {
	rt, db, _, gb := newQueueRouter(t)
	ctx := context.Background()
	svc, _ := db.GetDesiredService(ctx, "web")
	body, _ := json.Marshal(triggerBuildRequest{RepoURL: "https://example.com/web.git", Ref: "main"})
	now := time.Now()
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_ff1", ServiceName: "web", Image: "web:main", Source: store.DeployAttemptSourceManual,
		Status: store.DeployAttemptStatusQueued, StartedAt: now, QueuedAt: &now,
		Snapshot: store.NewDeployAttemptSnapshot(*svc), HeldRequest: `{"kind":"build","build":` + string(body) + `}`,
	}); err != nil {
		t.Fatal(err)
	}
	rt.deploySafety = brokenFreezeStore{db}
	rt.DrainDeployQueue(ctx)
	gb.assertNoStart(t)
	if got := attemptStatus(t, db, "dep_ff1").Status; got != store.DeployAttemptStatusQueued {
		t.Fatalf("status = %s, want queued", got)
	}
}
