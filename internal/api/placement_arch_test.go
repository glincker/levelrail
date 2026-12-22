package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// registryPinger is an amd64 control plane whose registry knows a few images.
type registryPinger struct {
	archPinger
	images map[string][]string
	asked  *int
}

func (p registryPinger) ImageArchs(_ context.Context, ref string) ([]string, error) {
	*p.asked++
	if a, ok := p.images[ref]; ok {
		return a, nil
	}
	return nil, errors.New("denied")
}

func TestPlacementArchRegistryImages(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t)
	ctx, asked := context.Background(), 0
	rt.localNodeID, rt.autoPlacementEnabled = "cp", true
	rt.dockerPinger = registryPinger{archPinger{"x86_64"}, map[string][]string{"arm:1": {"arm64"}, "multi:1": {"amd64", "arm64"}, "s390:1": {"s390x"}}, &asked}
	seedMNNode(t, db, "cp", nil)
	seedMNNode(t, db, "x86", nil)
	seedMNNode(t, db, "mystery", nil)
	setArch := func(id, arch string) {
		t.Helper()
		if err := db.UpdateNodeAgentInfo(ctx, id, store.NodeAgentInfo{Arch: arch}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	setArch("x86", "amd64")
	for name, image := range map[string]string{"armapp": "arm:1", "multi": "multi:1", "private": "private:1", "big": "s390:1"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: image, Replicas: 1}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceNode(ctx, name, "x86"); err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.checkPlacement(ctx, store.NodeMoveKindApp, "armapp", "cp"); err != nil || asked != 0 {
		t.Fatalf("one CPU type: err %v, registry asked %d times, want no lookup", err, asked)
	}
	seedMNNode(t, db, "arm", nil)
	setArch("arm", "aarch64")

	for _, tt := range []struct {
		app, node string
		ok        bool
	}{
		{"armapp", "cp", false},
		{"armapp", "", false},
		{"armapp", "arm", true},
		{"armapp", "mystery", true},
		{"armapp", "x86", true}, // it already runs there
		{"multi", "arm", true},
		{"private", "arm", true},
	} {
		err := rt.checkPlacement(ctx, store.NodeMoveKindApp, tt.app, tt.node)
		if (err == nil) != tt.ok || (err != nil && !errors.Is(err, placement.ErrNoEligibleNode)) {
			t.Errorf("%s on %q: err %v, want allowed %v", tt.app, tt.node, err, tt.ok)
		}
	}
	if err := db.SetNodeSchedulable(ctx, "mystery", false); err != nil {
		t.Fatal(err)
	}
	if d, err := rt.spreadDecision(ctx, store.NodeMoveKindApp, "armapp", "x86"); err != nil || d.NodeID != "arm" {
		t.Fatalf("spread = %q, %v, want arm", d.NodeID, err)
	}
	p := &drainPlacer{rt: rt, fromID: "x86"}
	if to, err := p.next(ctx, nil, drainRef{kind: store.NodeMoveKindApp, name: "armapp"}); err != nil || to != "arm" {
		t.Fatalf("drain = %q, %v, want arm", to, err)
	}
	if to, err := p.next(ctx, nil, drainRef{kind: store.NodeMoveKindApp, name: "big"}); err == nil {
		t.Fatalf("drain sent an s390x image to %q", to)
	}
	if to, _, err := rt.autoPlaceNode(ctx, true, placement.Resources{}, placementRules{ImageArchs: rt.createImageArchs(ctx, "arm:1")}); err != nil || to != "arm" {
		t.Fatalf("create = %q, %v, want arm", to, err)
	}
	if _, _, err := rt.autoPlaceNode(ctx, true, placement.Resources{}, placementRules{ImageArchs: rt.createImageArchs(ctx, "s390:1")}); !errors.Is(err, placement.ErrNoEligibleNode) {
		t.Fatalf("create with no matching server: %v", err)
	}
	if asked != 4 {
		t.Fatalf("registry asked %d times for 4 images, want one each", asked)
	}
	t.Setenv("APP_PLATFORM_MISMATCH", "warn")
	if err := rt.checkPlacement(ctx, store.NodeMoveKindApp, "armapp", "cp"); err != nil {
		t.Fatalf("warn mode refused: %v", err)
	}
}
