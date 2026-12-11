package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/placement"
)

func TestAutoPlaceSkipsNodesWithoutMeshPath(t *testing.T) {
	for _, tt := range []struct{ name, localID, want string }{
		{"only workers stays on control plane", "", ""},
		{"registered control plane wins", "node_local", "node_local"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			rt.localNodeID = tt.localID
			rt.SetMeshPaths(meshpath.NewTracker(tt.localID, nil, db))
			if tt.localID != "" {
				seedOnlineNode(t, db, tt.localID, "control-plane", true)
			}
			seedOnlineNode(t, db, "node_worker", "worker", true)
			got, _, err := rt.autoPlaceNode(context.Background(), false, placement.Resources{}, placementRules{})
			if err != nil || got != tt.want {
				t.Fatalf("autoPlaceNode() = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}
