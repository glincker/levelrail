package api

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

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

// placedArch is placedPlatform reduced to the CPU type.
func (rt *Router) placedArch(ctx context.Context, id string) string {
	return archOf(rt.placedPlatform(ctx, id))
}

func archOf(platform string) string {
	parts := strings.Split(platform, "/")
	if len(parts) < 2 {
		return ""
	}
	return placement.NormalizeArch(parts[1])
}

func archChecksOff() bool { return os.Getenv("APP_PLATFORM_MISMATCH") == "warn" }

// mixedFleet reports whether the servers are known to have more than one CPU type. With a single
// type no server choice can help, so registries are not asked.
func (rt *Router) mixedFleet(ctx context.Context) bool {
	if rt.nodes == nil {
		return false
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return false
	}
	first := ""
	for _, n := range nodes {
		a := placement.NormalizeArch(n.AgentArch)
		if a == "" || rt.isLocalNode(n.ID) {
			continue
		}
		if first != "" && a != first {
			return true
		}
		first = a
	}
	return first != "" && first != rt.placedArch(ctx, "")
}

// serviceImageArchs is the CPU types svc's image runs on, nil when unknown. mixed gates the registry lookup.
func (rt *Router) serviceImageArchs(ctx context.Context, svc store.DesiredService, mixed bool) []string {
	if archChecksOff() {
		return nil
	}
	platform := ""
	switch {
	case svc.Runtime != nil && svc.Runtime.Platform != "":
		platform = svc.Runtime.Platform
	case svc.LocalImageID() != "":
		platform = rt.placedPlatform(ctx, svc.NodeID)
	case mixed && svc.Image != "":
		return rt.registryImageArchs(ctx, svc.Image)
	}
	if a := archOf(platform); a != "" {
		return []string{a}
	}
	return nil
}

// createImageArchs is serviceImageArchs for an app that is not saved yet.
func (rt *Router) createImageArchs(ctx context.Context, image string) []string {
	return rt.serviceImageArchs(ctx, store.DesiredService{Image: image}, image != "" && !archChecksOff() && rt.mixedFleet(ctx))
}

// imageArchsOf loads kind/name and returns its image's CPU types and the nodes already running it.
// Databases have their own stricter check, so they report nothing here.
func (rt *Router) imageArchsOf(ctx context.Context, kind, name string) (archs, homes []string) {
	if kind != store.NodeMoveKindApp || rt.apps == nil || archChecksOff() {
		return nil, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil || svc == nil {
		return nil, nil
	}
	return rt.serviceImageArchs(ctx, *svc, rt.mixedFleet(ctx)), append([]string{svc.NodeID}, svc.ReplicaNodes...)
}

// runsAppAlready is true for a node in homes. The deploy check let the image start there, possibly
// under emulation, so placement must not evict it.
func (rt *Router) runsAppAlready(homes []string, id string) bool {
	local := func(id string) bool { return id == "" || id == controlHostID || id == rt.localNodeID }
	return slices.ContainsFunc(homes, func(h string) bool { return h == id || (local(h) && local(id)) })
}

// checkImageArch refuses a target whose CPU type cannot run the app's image.
func (rt *Router) checkImageArch(ctx context.Context, kind, name, nodeID string) error {
	archs, homes := rt.imageArchsOf(ctx, kind, name)
	if len(archs) == 0 || rt.runsAppAlready(homes, nodeID) {
		return nil
	}
	return archRefusal(name, archs, rt.placedArch(ctx, nodeID))
}

func archRefusal(name string, archs []string, have string) error {
	if placement.RunsOn(have, archs) {
		return nil
	}
	want := strings.Join(archs, " or ")
	return fmt.Errorf("%w: the image of app %q is built for %s and the target runs %s: pick a server with a %s CPU, or deploy an image built for %s",
		placement.ErrNoEligibleNode, name, want, have, want, have)
}

// withImageArch puts the image's CPU types on req so the decider can name them in its reason.
func (rt *Router) withImageArch(ctx context.Context, kind, name string, cands []placement.Candidate, req placement.Request) ([]placement.Candidate, placement.Request) {
	archs, homes := rt.imageArchsOf(ctx, kind, name)
	if len(archs) == 0 {
		return cands, req
	}
	req.ImageArchs = archs
	out := slices.Clone(cands)
	for i := range out {
		if rt.runsAppAlready(homes, out[i].ID) {
			out[i].Arch = ""
		}
	}
	return out, req
}
