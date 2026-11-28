package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleSetAppNode_SpreadAppMoveClearsReplicaNodes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Replicas: 2, NodeID: "node_a"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"node_a", "node_b"}); err != nil {
		t.Fatal(err)
	}
	seedNode(t, db, "node_d", "worker-d")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/node", `{"node_id":"node_d"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.NodeID != "node_d" || len(svc.ReplicaNodes) != 0 {
		t.Fatalf("node %q replicas %v, want node_d and the old spread cleared", svc.NodeID, svc.ReplicaNodes)
	}
}

// moveSpreadApp seeds a spread app on [A,B,C], moves it to dest with a runtime that always fails
// so the tombstone stays, and returns the nodes the tombstone covers.
func moveSpreadApp(t *testing.T, dest string) []string {
	t.Helper()
	db := openTestDB(t)
	resolver := func(string) (docker.Runtime, error) { return nil, errors.New("node offline") }
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(resolver))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Replicas: 3, NodeID: "node_a"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node_a"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceReplicaNodes(ctx, "web", []string{"node_a", "node_b", "node_c"}); err != nil {
		t.Fatal(err)
	}
	seedNode(t, db, dest, "worker-"+dest)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/node", `{"node_id":"`+dest+`"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	pending, err := db.ListPendingTeardowns(ctx)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %v (err %v), want one tombstone", pending, err)
	}
	nodes := strings.Split(pending[0].NodeID, ",")
	sort.Strings(nodes)
	return nodes
}

func TestHandleSetAppNode_SpreadMoveTearsDownEveryOldReplicaNode(t *testing.T) {
	t.Parallel()
	got := moveSpreadApp(t, "node_d")
	if !slices.Equal(got, []string{"node_a", "node_b", "node_c"}) {
		t.Fatalf("teardown nodes = %v, want a, b and c and not the new home", got)
	}
}

func TestHandleSetAppNode_SpreadMoveOntoReplicaSparesIt(t *testing.T) {
	t.Parallel()
	got := moveSpreadApp(t, "node_b")
	if !slices.Equal(got, []string{"node_a", "node_c"}) {
		t.Fatalf("teardown nodes = %v, want a and c and not b", got)
	}
}
