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
			if got.Allowed != tt.allowed || !strings.Contains(got.Refusal, tt.refusal) || (got.Remedy == "") != tt.allowed {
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

func TestMoveRemedy(t *testing.T) {
	tests := []struct{ name, kind, node, refusal, want string }{
		{"allowed", "app", "n1", "", ""},
		{"protected", "app", "n1", "locked; unprotect it first (CLI: apps unprotect web)", "levelrail-cli apps unprotect web"},
		{"running", "app", "n1", "app is already being moved", "levelrail-cli nodes moves"},
		{"same node", "app", "n1", "app is already on that node", "levelrail-cli nodes list"},
		{"cordoned", "app", "n1", "placement: no eligible node: node n1 is cordoned", "levelrail-cli nodes uncordon n1"},
		{"unreachable", "app", "n1", "the target node is not reachable", "levelrail-cli nodes doctor n1"},
		{"local unreachable", "app", "", "the target node is not reachable", "levelrail-cli nodes list"},
		{"copies", "database", "n1", "database has read copies; remove them first", "levelrail-cli databases copies list web"},
		{"recovery", "database", "n1", "point in time recovery archives do not carry across", "levelrail-cli pitr disable web"},
		{"gone", "database", "n1", `database "web" no longer exists`, "levelrail-cli databases list"},
		{"unknown", "app", "n1", "something new", "levelrail-cli nodes list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := moveRemedy(tt.kind, "web", tt.node, tt.refusal); got != tt.want {
				t.Fatalf("remedy = %q, want %q", got, tt.want)
			}
		})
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
