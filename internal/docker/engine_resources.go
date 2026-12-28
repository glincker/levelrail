package docker

import (
	"context"
	"fmt"
)

// EngineResources is the memory and CPU the daemon itself reports in /info.
// Under Docker Desktop that is the Linux VM's share, not the host's.
type EngineResources struct {
	MemoryTotalBytes int64
	CPUs             int
}

// EngineResourcesReader reads the daemon's own memory and CPU totals.
type EngineResourcesReader interface {
	EngineResources(ctx context.Context) (EngineResources, error)
}

// EngineResources implements EngineResourcesReader from /info.
func (c *Client) EngineResources(ctx context.Context) (EngineResources, error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return EngineResources{}, fmt.Errorf("docker: info: %w", err)
	}
	return EngineResources{MemoryTotalBytes: info.MemTotal, CPUs: info.NCPU}, nil
}
