package database

import (
	"context"
	"log/slog"
	"sync"

	"github.com/glincker/levelrail/internal/docker"
)

// WithRestartPolicy sets where the Docker restart policy for database
// containers comes from. It is read on every pass, so a stored change applies
// without a restart.
func WithRestartPolicy(get func(context.Context) string) Option {
	return func(c *Controller) { c.restartPolicy = get }
}

// restartPolicyFor returns the policy to create the container with, "" for
// Docker's "no". Only the two policies that bring a database back after a
// host reboot are honored.
func (c *Controller) restartPolicyFor(ctx context.Context) string {
	if c.restartPolicy == nil {
		return ""
	}
	switch p := c.restartPolicy(ctx); p {
	case "unless-stopped", "on-failure":
		return p
	}
	return ""
}

// syncRestartPolicy upgrades a running container created before the default
// through the update API. It never recreates or restarts the database, and a
// failure is logged and never fails the pass.
func (c *Controller) syncRestartPolicy(ctx context.Context, state *docker.ContainerState, nodeID string) {
	syncer, ok := c.runtime.(docker.RestartPolicySyncer)
	want := c.restartPolicyFor(ctx)
	if state == nil || want == "" {
		return
	}
	if !ok {
		if nodeID != "" && warnRemoteRestartPolicyOnce(nodeID) {
			slog.Warn("reconcile: in-place restart policy update is not supported on this node, databases created before the default keep their policy until recreated", slog.String("node", nodeID), slog.String("policy", want))
		}
		return
	}
	changed, err := syncer.SyncRestartPolicy(ctx, state.ID, want)
	if err != nil {
		slog.Warn("reconcile: database restart policy sync failed", slog.String("database", c.dbName), slog.String("error", err.Error()))
		return
	}
	if changed {
		slog.Info("reconcile: database restart policy updated in place", slog.String("database", c.dbName), slog.String("policy", want))
	}
}

// remoteRestartPolicyWarned keeps the unsupported warning to one line per node, not one per pass.
var remoteRestartPolicyWarned sync.Map

func warnRemoteRestartPolicyOnce(nodeID string) bool {
	_, seen := remoteRestartPolicyWarned.LoadOrStore(nodeID, struct{}{})
	return !seen
}
