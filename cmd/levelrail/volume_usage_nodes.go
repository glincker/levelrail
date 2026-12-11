package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/telemetry"
)

type namedVolumes interface {
	ListNamedVolumes(ctx context.Context) ([]docker.NamedVolume, error)
}

type volumeNodes struct {
	local       namedVolumes
	localNodeID string
	registry    *agent.Registry
	// remoteDisk returns the capacity an agent reported; zero total means unknown.
	remoteDisk func(nodeID string) (total, free int64)
	dataRoot   string
}

func (n volumeNodes) read(ctx context.Context, nodeID string) (volumeNode, error) {
	// ref: f987777f8d35
	if nodeID == "" || nodeID == n.localNodeID {
		vols, err := n.local.ListNamedVolumes(ctx)
		if err != nil {
			return volumeNode{}, err
		}
		total, used, err := telemetry.HostDiskBytes(n.dataRoot)
		if err != nil {
			return volumeNode{}, err
		}
		return volumeNode{volumes: vols, total: total, free: max(total-used, 0)}, nil
	}
	if n.registry == nil {
		return volumeNode{}, errors.New("node is not connected")
	}
	transport, err := n.registry.Resolve(nodeID)
	if err != nil {
		return volumeNode{}, err
	}
	lister, ok := transport.(interface {
		ListNodeVolumes(ctx context.Context) ([]docker.NamedVolume, error)
	})
	if !ok {
		return volumeNode{}, agent.ErrAgentLacksCapability
	}
	vols, err := lister.ListNodeVolumes(ctx)
	if err != nil {
		return volumeNode{}, err
	}
	total, free := n.remoteDisk(nodeID)
	return volumeNode{volumes: vols, total: total, free: free}, nil
}

// wireVolumeUsage enables volume_usage alert rules and starts the sampler.
func wireVolumeUsage(ctx context.Context, e *alerting.Engine, nodes volumeNodes, svcs volumeUsageServices, w volumeUsageWriter, policy func() alerting.VolumePolicy, logger *slog.Logger) {
	nodes.dataRoot = os.Getenv("APP_VOLUME_USAGE_TOTAL_PATH")
	if nodes.dataRoot == "" {
		nodes.dataRoot = volumeUsageDefaultTotalPath
	}
	v := &volumeUsage{
		node: nodes.read, services: svcs, writer: w, logger: logger,
		interval: func() time.Duration { return policy().SampleInterval },
	}
	e.SetVolumeUsage(v, policy)
	v.run(ctx, volumeUsageCheckEvery)
}
