package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestNameHeldByDeletedAppIsExplained(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	answer := func(name string) string {
		w := httptest.NewRecorder()
		rt.writeNameTaken(ctx, w, name, "taken")
		if w.Code != http.StatusConflict {
			t.Fatalf("status = %d", w.Code)
		}
		return w.Body.String()
	}
	if got := answer("free"); !strings.Contains(got, `"taken"`) {
		t.Fatalf("plain name: %q", got)
	}
	if err := db.AddRecentlyDeleted(ctx, store.RecentlyDeleted{Kind: store.RecentlyDeletedApp, Name: "gone", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	got := answer("gone")
	for _, want := range []string{errCodeAppNameHeld, "was deleted", "held until", "apps restore gone", "apps purge gone --confirm gone", "another name"} {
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
