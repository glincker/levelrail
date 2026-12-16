package application

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// WorkloadIdentityMounts hands out the read only identity directory of an app
// that has workload identity on. ok is false when the app has it off.
type WorkloadIdentityMounts interface {
	Mount(ctx context.Context, app string) (hostDir, containerDir string, ok bool, err error)
}

// WithWorkloadIdentity wires the token directory source; without it no identity mount is added.
func WithWorkloadIdentity(m WorkloadIdentityMounts) Option {
	// ref: 51ade3de7b43
	return func(ctrl *Controller) { ctrl.workloadIdentity = m }
}

// applyWorkloadIdentity binds the app's token directory read only. Tokens live on the
// control plane host, so an app placed on another node simply gets none.
func (c *Controller) applyWorkloadIdentity(ctx context.Context, desired *store.DesiredService, spec *docker.ContainerSpec) error {
	if c.workloadIdentity == nil {
		return nil
	}
	local := ""
	if c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	if !SameNode(desired.NodeID, "", local) {
		return nil
	}
	host, target, ok, err := c.workloadIdentity.Mount(ctx, desired.Name)
	if err != nil {
		return fmt.Errorf("workload identity mount for %s: %w", desired.Name, err)
	}
	if ok {
		spec.BindMounts = append(spec.BindMounts, docker.BindMount{HostPath: host, ContainerPath: target, ReadOnly: true})
	}
	return nil
}
