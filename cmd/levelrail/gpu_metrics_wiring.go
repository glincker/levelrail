package main

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/telemetry"
)

type dockerNames struct{ client *docker.Client }

// ContainerNames implements api.ContainerNamer.
func (d dockerNames) ContainerNames(ctx context.Context) (map[string]string, error) {
	// ref: 1fd503d63d5a
	list, err := d.client.ListByPrefix(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, c := range list {
		out[c.ID] = strings.TrimPrefix(c.Name, "/")
	}
	return out, nil
}

// gpuMetricsOption wires the live GPU memory view.
func gpuMetricsOption(client *docker.Client) api.Option {
	if client == nil {
		return func(*api.Router) {}
	}
	return api.WithGPUMetrics(gpu.ExecRunner{}, dockerNames{client})
}

// startHostGPUTelemetry records this host's GPU series; hosts without nvidia-smi record nothing.
func (s *bootState) startHostGPUTelemetry(resourceID string, db *telemetry.DB, interval time.Duration) {
	telemetry.RunHostGPU(s.ctx, resourceID, db, gpu.ExecRunner{}, interval, slog.Default())
}
