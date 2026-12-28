package docker

import (
	"context"
	"fmt"
)

// HostCapabilities is what /info says this daemon can enforce, and where it
// keeps its data. Appliance kernels often lack CPU quota.
type HostCapabilities struct {
	CPUQuota      bool
	CPUShares     bool
	PidsLimit     bool
	CgroupVersion string
	StorageDriver string
	RootDir       string
}

// HostCapabilities reads the capability facts from /info.
func (c *Client) HostCapabilities(ctx context.Context) (HostCapabilities, error) {
	info, err := c.daemonInfo(ctx)
	if err != nil {
		return HostCapabilities{}, fmt.Errorf("docker: info: %w", err)
	}
	return HostCapabilities{
		CPUQuota: info.CPUCfsQuota && info.CPUCfsPeriod, CPUShares: info.CPUShares, PidsLimit: info.PidsLimit, CgroupVersion: info.CgroupVersion,
		StorageDriver: info.Driver, RootDir: info.DockerRootDir,
	}, nil
}
