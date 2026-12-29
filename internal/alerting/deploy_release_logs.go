package alerting

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// ReleaseContainers lists containers so a failed deploy notification quotes only its own release.
type ReleaseContainers interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
}

// WithReleaseContainers enables runtime log lines on failed deploy notifications; without it none are sent.
func (d *DeployDispatcher) WithReleaseContainers(c ReleaseContainers) *DeployDispatcher {
	// ref: 94946c5a130f
	d.containers = c
	return d
}

// releaseRuntimeLines is the output of containers created by this attempt. An earlier release's
// lines hold its users' requests, so anything that cannot be attributed is left out.
func (d *DeployDispatcher) releaseRuntimeLines(ctx context.Context, resourceID, attemptID string) []string {
	app, ok := strings.CutPrefix(resourceID, "service:")
	if !ok || d.runtime == nil || d.containers == nil || d.facts == nil || attemptID == "" {
		return nil
	}
	attempts, err := d.facts.ListDeployAttempts(ctx, app)
	if err != nil {
		d.logger.Warn("alerting: deploy notification attempt lookup failed",
			slog.String("resource_id", resourceID), slog.String("error", err.Error()))
		return nil
	}
	var started time.Time
	for _, a := range attempts {
		if a.ID == attemptID {
			started = a.StartedAt
		}
	}
	if started.IsZero() {
		return nil
	}
	list, err := d.containers.ListByPrefix(ctx, app+"-")
	if err != nil {
		d.logger.Warn("alerting: deploy notification container lookup failed",
			slog.String("resource_id", resourceID), slog.String("error", err.Error()))
		return nil
	}
	// Docker reports creation time in whole seconds.
	since := started.Truncate(time.Second)
	var ids []string
	for _, c := range list {
		if c.ID != "" && !c.Created.IsZero() && !c.Created.Before(since) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	entries, err := d.runtime.QueryLogs(ctx, resourceID, since, time.Now(), "")
	if err != nil {
		d.logger.Warn("alerting: deploy notification log lookup failed",
			slog.String("resource_id", resourceID), slog.String("error", err.Error()))
	}
	var lines []string
	for _, e := range entries {
		if containerOwned(ids, e.ContainerID) {
			lines = append(lines, e.Message)
		}
	}
	return lines
}

// containerOwned matches either a short or a full container id.
func containerOwned(ids []string, id string) bool {
	for _, want := range ids {
		if id != "" && (strings.HasPrefix(want, id) || strings.HasPrefix(id, want)) {
			return true
		}
	}
	return false
}
