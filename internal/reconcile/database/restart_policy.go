package database

import (
	"context"
	"fmt"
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
	// A fenced database must not be brought back by Docker, which checks no epoch.
	if c.fence != nil || c.restartPolicy == nil {
		return ""
	}
	switch p := c.restartPolicy(ctx); p {
	case "unless-stopped", "on-failure":
		return p
	}
	return ""
}

// syncRestartPolicy upgrades a running container created before the default
// through the update API. It never recreates or restarts the database. Only a
// fenced database gets an error back: Docker would restart it without an epoch check.
func (c *Controller) syncRestartPolicy(ctx context.Context, state *docker.ContainerState, nodeID string) error {
	syncer, ok := c.runtime.(docker.RestartPolicySyncer)
	want := c.restartPolicyFor(ctx)
	if c.fence != nil {
		want = restartPolicyNo
	}
	if state == nil || want == "" {
		return nil
	}
	if !ok {
		if c.fence != nil {
			// A labeled container was created under the fence, so without a policy.
			if _, labeled := state.Labels[fenceEpochLabelKey]; labeled {
				return nil
			}
			return fmt.Errorf("%w: this node cannot clear the restart policy of the old container", errFenced)
		}
		if nodeID != "" && warnRemoteRestartPolicyOnce(nodeID) {
			slog.Warn("reconcile: in-place restart policy update is not supported on this node, databases created before the default keep their policy until recreated", slog.String("node", nodeID), slog.String("policy", want))
		}
		return nil
	}
	changed, err := syncer.SyncRestartPolicy(ctx, state.ID, want)
	if err != nil {
		if c.fence != nil {
			return fmt.Errorf("clear restart policy of fenced database: %w", err)
		}
		slog.Warn("reconcile: database restart policy sync failed", slog.String("database", c.dbName), slog.String("error", err.Error()))
		return nil
	}
	if changed {
		slog.Info("reconcile: database restart policy updated in place", slog.String("database", c.dbName), slog.String("policy", want))
	}
	return nil
}

// remoteRestartPolicyWarned keeps the unsupported warning to one line per node, not one per pass.
var remoteRestartPolicyWarned sync.Map

func warnRemoteRestartPolicyOnce(nodeID string) bool {
	_, seen := remoteRestartPolicyWarned.LoadOrStore(nodeID, struct{}{})
	return !seen
}
