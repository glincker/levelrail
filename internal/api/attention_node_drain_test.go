package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestNodeDrainAttention(t *testing.T) {
	_, db := newTestRouter(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMultiNode(db, nodemove.Config{}, 21000, 21999))
	ctx := t.Context()
	admin := storeUserWithAbilitiesForTest(t, db, "root@example.com", []string{AbilityRoot})
	r, err := attentionViewerRequest(ctx, admin.ID, []string{AbilityRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "edge-1", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetNodeSchedulable(ctx, "n1", false); err != nil {
		t.Fatal(err)
	}
	drain := func(id, started, status, msg string) {
		t.Helper()
		if err := db.CreateNodeDrain(ctx, store.NodeDrain{ID: id, NodeID: "n1", StartedAt: started}); err != nil {
			t.Fatal(err)
		}
		if status == store.NodeMoveStatusRunning {
			return
		}
		if err := db.SaveNodeDrain(ctx, store.NodeDrain{ID: id, Status: status, Error: msg, UpdatedAt: started, FinishedAt: started}); err != nil {
			t.Fatal(err)
		}
	}
	listed := func() int { return len(rt.nodeDrainAttentionItems(r, []string{AbilityRoot})) }

	drain("dr1", "2026-10-01T00:00:00Z", store.NodeMoveStatusFailed, "moving app web failed: no space")
	if listed() != 1 {
		t.Fatal("want an item for a failed drain on a cordoned node")
	}
	if got := rt.nodeDrainAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("non admin = %+v", got)
	}
	drain("dr2", "2026-10-02T00:00:00Z", store.NodeMoveStatusRunning, "")
	if listed() != 0 {
		t.Fatal("a running drain is not stopped")
	}
	if err := db.SaveNodeDrain(ctx, store.NodeDrain{ID: "dr2", Status: store.NodeMoveStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	if listed() != 0 {
		t.Fatal("a later success clears the item")
	}
	drain("dr3", "2026-10-03T00:00:00Z", store.NodeDrainStatusPartial, "could not move: model m")
	if listed() != 1 {
		t.Fatal("want an item for a partial drain")
	}
	if err := db.SetNodeSchedulable(ctx, "n1", true); err != nil {
		t.Fatal(err)
	}
	if listed() != 0 {
		t.Fatal("uncordoned clears the item")
	}
}
