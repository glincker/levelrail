package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
