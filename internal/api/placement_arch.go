package api

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// placedPlatform is the container platform of any placement target, the control plane included; empty when unknown.
func (rt *Router) placedPlatform(ctx context.Context, id string) string {
	// ref: d226b96e2474
	if id == "" || id == controlHostID || id == rt.localNodeID {
		return rt.containerPlatform(ctx)
	}
	return rt.nodeContainerPlatform(ctx, id)
}

// builtPlatform is the only platform an app's locally built image runs on, empty when any node may take it.
func (rt *Router) builtPlatform(ctx context.Context, kind, name string) string {
	if kind != store.NodeMoveKindApp || rt.apps == nil || os.Getenv("APP_PLATFORM_MISMATCH") == "warn" {
		return ""
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil || svc == nil || svc.LocalImageID() == "" {
		return ""
	}
	if svc.Runtime != nil && svc.Runtime.Platform != "" {
		return svc.Runtime.Platform
	}
	return rt.placedPlatform(ctx, svc.NodeID)
}

// checkImageArch refuses a target that cannot run the image already built for the app.
func (rt *Router) checkImageArch(ctx context.Context, kind, name, nodeID string) error {
	want, have := rt.builtPlatform(ctx, kind, name), rt.placedPlatform(ctx, nodeID)
	if want == "" || have == "" || build.SamePlatform(want, have) {
		return nil
	}
	return fmt.Errorf("%w: the image of app %q is built for %s and the target runs %s: pick a %s node, or deploy it from source on the new node", placement.ErrNoEligibleNode, name, want, have, want)
}

// sameArchCandidates keeps drain, failover and placement off nodes that cannot run the built image.
func (rt *Router) sameArchCandidates(ctx context.Context, kind, name string, cands []placement.Candidate) []placement.Candidate {
	if rt.builtPlatform(ctx, kind, name) == "" {
		return cands
	}
	return slices.DeleteFunc(slices.Clone(cands), func(c placement.Candidate) bool {
		return rt.checkImageArch(ctx, kind, name, c.ID) != nil
	})
}
