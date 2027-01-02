package alerting

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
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
	started, err := d.attemptStart(ctx, app, attemptID)
	if err != nil {
		d.logger.Warn("alerting: deploy notification attempt lookup failed",
			slog.String("resource_id", resourceID), slog.String("error", err.Error()))
		return nil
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

// attemptStart is when app's attempt attemptID started, zero when app has no such attempt.
func (d *DeployDispatcher) attemptStart(ctx context.Context, app, attemptID string) (time.Time, error) {
	if one, ok := d.facts.(interface {
		GetDeployAttempt(ctx context.Context, id string) (*store.DeployAttempt, error)
	}); ok {
		got, err := one.GetDeployAttempt(ctx, attemptID)
		if errors.Is(err, store.ErrDeployAttemptNotFound) {
			return time.Time{}, nil
		}
		if err != nil || got.ServiceName != app {
			return time.Time{}, err
		}
		return got.StartedAt, nil
	}
	attempts, err := d.facts.ListDeployAttempts(ctx, app)
	if err != nil {
		return time.Time{}, err
	}
	for _, a := range attempts {
		if a.ID == attemptID {
			return a.StartedAt, nil
		}
	}
	return time.Time{}, nil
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
