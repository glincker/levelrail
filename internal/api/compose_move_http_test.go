package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// blockedPullRuntime holds a move in its pre-pull step until the move is cancelled.
type blockedPullRuntime struct{ runningAppRuntime }

func (*blockedPullRuntime) PullImage(ctx context.Context, _ string, _ *docker.RegistryAuth) error {
	<-ctx.Done()
	return ctx.Err()
}

var _ docker.ImagePuller = (*blockedPullRuntime)(nil)

func TestComposeMoveHTTP(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	fake := &blockedPullRuntime{}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	ctx := context.Background()
	const stack = "/api/v1/apps/mvstack/compose"
	composeDo(t, rt, cookie, http.MethodPost, stack,
		"services:\n  api:\n    image: nginx:1.27\n  web:\n    image: nginx:1.27\n    depends_on: [api]\n", http.StatusOK)
	seedMNNode(t, db, "n1", nil)

	composeDo(t, rt, cookie, http.MethodGet, stack+"/move/preview", "", http.StatusBadRequest)
	composeDo(t, rt, cookie, http.MethodGet, stack+"/move", "", http.StatusNotFound)
	composeDo(t, rt, cookie, http.MethodDelete, stack+"/move", "", http.StatusConflict)

	var started composeMoveResource
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodPost, stack+"/move", `{"node_id":"n1"}`, http.StatusAccepted), &started); err != nil {
		t.Fatal(err)
	}
	if started.Status != store.ComposeMoveRunning || started.ToNodeID != "n1" {
		t.Fatalf("started = %+v", started)
	}
	saved, err := db.GetComposeMove(ctx, "mvstack")
	if err != nil || saved.ToNodeID != "n1" || len(saved.Members) != 2 {
		t.Fatalf("saved move = %+v, err = %v", saved, err)
	}
	composeDo(t, rt, cookie, http.MethodPost, stack+"/move", `{"node_id":"n1"}`, http.StatusConflict)
	composeDo(t, rt, cookie, http.MethodDelete, stack+"/move", "", http.StatusAccepted)

	// The lock is free only once the background move has finished.
	deadline := time.After(5 * time.Second)
	for mu := composeGitLock("mvstack"); !mu.TryLock(); {
		select {
		case <-deadline:
			t.Fatal("cancelled move did not finish")
		case <-time.After(5 * time.Millisecond):
		}
	}
	composeGitLock("mvstack").Unlock()
	var got composeMoveResource
	if err := json.Unmarshal(composeDo(t, rt, cookie, http.MethodGet, stack+"/move", "", http.StatusOK), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != store.ComposeMoveReverted || !strings.Contains(got.Detail, "cancelled by") {
		t.Fatalf("after cancel = %+v", got)
	}
}

func TestComposeMoveHTTP_AlreadyOnTarget(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	ctx := context.Background()
	const stack = "/api/v1/apps/stayput/compose"
	composeDo(t, rt, cookie, http.MethodPost, stack, "services:\n  web:\n    image: nginx:1.27\n", http.StatusOK)
	seedMNNode(t, db, "n1", nil)
	if err := db.UpdateServiceNode(ctx, "stayput-web", "n1"); err != nil {
		t.Fatal(err)
	}

	composeDo(t, rt, cookie, http.MethodPost, stack+"/move", `{"node_id":"n1"}`, http.StatusConflict)
	composeDo(t, rt, cookie, http.MethodGet, stack+"/move", "", http.StatusNotFound)
}
