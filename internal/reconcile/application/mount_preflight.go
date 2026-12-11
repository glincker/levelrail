package application

import (
	"fmt"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// ReasonBindMountNotMounted marks an app held back because a require-mount bind path is not a mounted disk.
const ReasonBindMountNotMounted = "BindMountNotMounted"

// ReasonBindMountRemoteNodeUnchecked marks an app on a remote node whose requireMount is not checked.
const ReasonBindMountRemoteNodeUnchecked = "BindMountRemoteNodeUnchecked"

// WithLocalNodeID sets the control plane's own node ID, so the mount check
// knows which apps run on this host even with no mesh resolver.
func WithLocalNodeID(id string) Option {
	return func(c *Controller) { c.localNodeID = id }
}

// WithMountCheck replaces the host mount check, for tests.
func WithMountCheck(fn func(hostPath string) error) Option {
	// ref: b422d96c70ee
	return func(c *Controller) { c.mountCheck = fn }
}

// mountBlock returns a not-ready result when a require-mount bind path is not
// on a mounted disk. It runs every pass, so a later unmount raises the alert
// while running containers are left alone; nil when nothing is required.
func (c *Controller) mountBlock(desired *store.DesiredService) *reconcile.Result {
	c.mountNote = ""
	if !HasRequireMount(desired) {
		return nil
	}
	local := c.localNodeID
	if local == "" && c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	// The check reads this host's mount table, so it only fits local apps.
	if !SameNode(desired.NodeID, "", local) {
		c.mountNote = "requireMount is not checked for apps on remote nodes, make sure the disk is mounted on that node"
		return nil
	}
	check := c.mountCheck
	if check == nil {
		check = bindmount.CheckMounted
	}
	for _, m := range desired.BindMounts {
		if !m.RequireMount {
			continue
		}
		if err := check(m.HostPath); err != nil {
			res := notReady(ReasonBindMountNotMounted, fmt.Errorf("service %q: %w", c.serviceName, err))
			return &res
		}
	}
	return nil
}

// HasRequireMount reports whether any bind mount of the service needs its disk mounted.
func HasRequireMount(desired *store.DesiredService) bool {
	for _, m := range desired.BindMounts {
		if m.RequireMount {
			return true
		}
	}
	return false
}
