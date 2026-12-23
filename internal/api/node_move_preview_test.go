package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewMove(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	seedMNNode(t, db, "n1", nil)
	seedMNNode(t, db, "cordoned", nil)
	if err := db.SetNodeSchedulable(context.Background(), "cordoned", false); err != nil {
		t.Fatal(err)
	}
	seedMNApp(t, db, "")

	tests := []struct {
		name, query, refusal string
		allowed              bool
	}{
		{"auto target", "", "", true},
		{"explicit target", "?node_id=n1", "", true},
		{"cordoned target", "?node_id=cordoned", "cordon", false},
		{"same node", "?node_id=local", "already on that node", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := mnDo(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/move/preview"+tt.query, "")
			var got movePreviewResource
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
			}
			if got.Allowed != tt.allowed || !strings.Contains(got.Refusal, tt.refusal) {
				t.Fatalf("preview = %+v", got)
			}
			if tt.allowed && (got.ToNodeID != "n1" || got.Method != "image_pull" || got.Downtime) {
				t.Fatalf("preview = %+v", got)
			}
		})
	}

	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil || svc.NodeID != "" {
		t.Fatalf("preview changed placement: %+v err %v", svc, err)
	}
	moves, err := db.ListNodeMoves(context.Background(), store.NodeMoveFilter{})
	if err != nil || len(moves) != 0 {
		t.Fatalf("preview stored a move: %v %v", moves, err)
	}
}

func TestCheckDatabaseMeshPort(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.CheckDatabaseMeshPort(ctx, "a", 21000, 21000); err != nil {
		t.Fatal(err)
	}
	if port, _ := db.GetDatabaseMeshPort(ctx, "a"); port != 0 {
		t.Fatalf("check reserved port %d", port)
	}
}
