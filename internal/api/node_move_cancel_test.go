package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeMoveCancel(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	seedMNNode(t, db, "n1", nil)
	seedMNApp(t, db, "")
	start := func() string {
		t.Helper()
		rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/move", `{"node_id":"n1"}`)
		var m nodeMoveResource
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != http.StatusAccepted {
			t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
		}
		return m.ID
	}
	cancel := func(id string, want int) string {
		t.Helper()
		rec := mnDo(t, rt, cookie, http.MethodPost, "/api/v1/node-moves/"+id+"/cancel", "")
		if rec.Code != want {
			t.Fatalf("cancel = %d, want %d: %s", rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	ctx := context.Background()
	cancel("mv_none", http.StatusNotFound)

	id := start()
	if body := cancel(id, http.StatusAccepted); !strings.Contains(body, `"cancel_requested":true`) {
		t.Fatalf("body = %s", body)
	}
	got, err := rt.multiNode.runner.Advance(ctx, id)
	if err != nil || got.Status != store.NodeMoveStatusRolledBack {
		t.Fatalf("move = %s err = %v, want rolled_back", got.Status, err)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); svc.NodeID != "" {
		t.Fatalf("placement = %q, want still on the source", svc.NodeID)
	}
	cancel(id, http.StatusConflict)

	id = start()
	if _, err := rt.multiNode.runner.Advance(ctx, id); err != nil {
		t.Fatal(err)
	}
	if body := cancel(id, http.StatusConflict); !strings.Contains(body, "too late") {
		t.Fatalf("body = %s", body)
	}
}
