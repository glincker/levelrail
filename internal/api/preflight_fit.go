package api

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/willitfit"
)

func (rt *Router) fitThresholds() willitfit.Thresholds {
	// ref: a0c153f8cc22
	t, err := willitfit.FromEnv(os.LookupEnv)
	if err != nil {
		rt.logger.Warn("api: preflight: fit thresholds ignored", slog.String("error", err.Error()))
		return willitfit.DefaultThresholds()
	}
	return t
}

// preflightServerFit describes nodeID without existing, the stored app being checked.
func (rt *Router) preflightServerFit(ctx context.Context, nodeID string, existing *store.DesiredService) (willitfit.Server, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return willitfit.Server{}, fmt.Errorf("list apps: %w", err)
	}
	local := rt.isLocalNode(nodeID)
	var committed, own placement.Resources
	for _, s := range services {
		if s.NodeID != nodeID && (!local || !rt.isLocalNode(s.NodeID)) {
			continue
		}
		if existing != nil && s.Name == existing.Name {
			own = serviceRequests(s.Resources, s.Replicas)
			continue
		}
		committed = committed.Add(serviceRequests(s.Resources, s.Replicas))
	}
	id := nodeID
	if local {
		if id = rt.localNodeID; id == "" {
			id = controlHostID
		}
	}
	capacity := rt.usableCapacity(ctx, id)
	server := willitfit.Server{
		CPUMilli: capacity.CPUMilli, MemoryBytes: capacity.MemoryBytes,
		// CPU use is not sampled here, so CPU is judged on declared limits alone.
		UsedCPUMilli:      placement.Measured(committed.CPUMilli),
		CommittedCPUMilli: committed.CPUMilli, CommittedMemoryBytes: committed.MemoryBytes,
	}
	if s, ok := rt.nodeSample(id); ok && s.MemTotal > 0 {
		used := int64(min(s.MemTotal-min(s.MemAvail, s.MemTotal), 1<<62)) //nolint:gosec // clamped to int64 range
		server.UsedMemoryBytes = placement.Measured(max(used-own.MemoryBytes, 0))
	}
	return server, nil
}
