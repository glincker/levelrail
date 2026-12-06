package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestNameHeldByDeletedAppIsExplained(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if got := rt.nameTakenMessage(ctx, "free"); got != "an app with this name already exists" {
		t.Fatalf("plain name: %q", got)
	}
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "gone", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	got := rt.nameTakenMessage(ctx, "gone")
	for _, want := range []string{"was deleted", "held until", "/api/v1/recently-deleted/app/gone/restore", "another name"} {
		if !strings.Contains(got, want) {
			t.Fatalf("message %q lacks %q", got, want)
		}
	}
	if !rt.deletedNameReserved(ctx, "gone") {
		t.Fatal("reservation must stay so undo keeps its history")
	}
}

func TestDeleteRemovesRollbackImagesOnLocalNodeID(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.localNodeID = "local_abc"
	inv := &fakeImageInventory{}
	// Like the real resolver: only "" is the local node, any other id needs a registered agent.
	rt.imageInventory = func(id string) (docker.ImageInventory, error) {
		if id != "" {
			return nil, errors.New("no agent for node " + id)
		}
		return inv, nil
	}
	pins := []store.RollbackPin{{PinRef: "web:pin-1"}, {PinRef: "web:pin-2"}}
	rt.removeAppImages(context.Background(), "web", "local_abc", pins)
	if len(inv.removed) != 2 {
		t.Fatalf("removed %v, want both pinned images", inv.removed)
	}
}
