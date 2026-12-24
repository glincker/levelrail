package api

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDeleteKeepsImagesAnotherAppUses(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for name, svc := range map[string]store.DesiredService{
		"copy":   {Image: "web:abc"},
		"latest": {Image: "web"},
		"byid":   {Image: "moved:1", ImageID: "sha256:id", ImageIDRef: "moved:1"},
		"pinned": {Image: "t-rollback/web:dep1"},
	} {
		svc.Name, svc.Port = name, 80
		if err := db.SaveSuspendedDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	inv := &fakeImageInventory{records: []docker.ImageRecord{
		{ID: "sha256:a", Tags: []string{"web:abc", "web:alias"}},
		{ID: "sha256:l", Tags: []string{"web:latest"}},
		{ID: "sha256:id", Tags: []string{"web:only"}},
		{ID: "sha256:o", Tags: []string{"web:old"}},
	}}
	rt.imageInventory = func(string) (docker.ImageInventory, error) { return inv, nil }
	rt.removeAppImages(ctx, "web", "", []store.RollbackPin{{PinRef: "t-rollback/web:dep1"}, {PinRef: "t-rollback/web:dep2"}})
	sort.Strings(inv.removed)
	if got := strings.Join(inv.removed, ","); got != "t-rollback/web:dep2,web:alias,web:old" {
		t.Fatalf("removed = %q", got)
	}
}

type unreadableApps struct{ AppStore }

func (unreadableApps) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, errors.New("database is locked")
}

func TestArtifactCleanupNeedsAConfirmedMissingApp(t *testing.T) {
	rt, _ := newTestRouter(t)
	inv := &fakeImageInventory{records: []docker.ImageRecord{{ID: "sha256:a", Tags: []string{"web:abc"}}}}
	rt.imageInventory = func(string) (docker.ImageInventory, error) { return inv, nil }
	live := rt.apps
	rt.apps = unreadableApps{live}
	rt.removeAppArtifactsUnlessReused(context.Background(), "web", "")
	if len(inv.removed) != 0 {
		t.Fatalf("removed %v while the app row was unreadable", inv.removed)
	}
	rt.apps = live
	rt.removeAppArtifactsUnlessReused(context.Background(), "web", "")
	if len(inv.removed) != 1 {
		t.Fatalf("removed %v, want the image of the missing app", inv.removed)
	}
}
