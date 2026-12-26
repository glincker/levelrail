package api

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/store"
)

// checkGPUChange refuses a new or changed GPU request the app's server cannot
// satisfy at all. A server that has not reported a GPU snapshot is let through.
func (rt *Router) checkGPUChange(ctx context.Context, nodeID string, next, stored *store.ServiceResources) error {
	// ref: 3d9c77db18a7
	if next == nil || next.GPU == nil || rt.models == nil {
		return nil
	}
	if stored != nil && stored.GPU != nil && stored.GPU.Count == next.GPU.Count && slices.Equal(stored.GPU.DeviceIDs, next.GPU.DeviceIDs) {
		return nil
	}
	want := max(next.GPU.Count, len(next.GPU.DeviceIDs))
	if next.GPU.Count == 0 && len(next.GPU.DeviceIDs) == 0 {
		return nil
	}
	info, known, err := rt.models.NodeGPU(ctx, nodeID)
	if err != nil {
		rt.logger.Error("api: apps: read node gpu failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
		return nil
	}
	if !known {
		return nil
	}
	switch {
	case !info.Present:
		return resourcesError{"resources.gpu: this app's server has no GPU"}
	case !info.RuntimeInstalled:
		return resourcesError{"resources.gpu: Docker on this server has no nvidia runtime. " + gpu.InstallHint}
	case want > info.Count():
		return resourcesError{fmt.Sprintf("resources.gpu: %d requested, this server has %d", want, info.Count())}
	}
	return nil
}
