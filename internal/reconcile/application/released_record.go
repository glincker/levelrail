package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// handoffRecordStore keeps which containers a handoff stopped, until the new release serves. So a record
// also means the handoff was never settled, and a prune spares what it names.
type handoffRecordStore interface {
	SaveReleasedContainers(ctx context.Context, containers []store.ReleasedContainer) error
	ListReleasedContainers(ctx context.Context, service string) ([]store.ReleasedContainer, error)
	ForgetReleasedContainer(ctx context.Context, containerID string) error
	ForgetReleasedContainers(ctx context.Context, service string) error
}

var errReleasedRecord = errors.New("the record of the stopped release is not usable")

// recordReleased saves toStop before it is stopped, so a restart right after the stop still finds it.
func (c *Controller) recordReleased(ctx context.Context, toStop []docker.ContainerState) error {
	// ref: c360144dda44
	rs, ok := c.store.(handoffRecordStore)
	if !ok {
		return nil
	}
	now := time.Now()
	out := make([]store.ReleasedContainer, 0, len(toStop))
	for _, cs := range toStop {
		out = append(out, store.ReleasedContainer{ContainerID: cs.ID, ServiceName: c.serviceName, ContainerName: cs.Name, ReleasedAt: now})
	}
	if err := rs.SaveReleasedContainers(ctx, out); err != nil {
		return fmt.Errorf("%w: save it before the stop: %w", errReleasedRecord, err)
	}
	return nil
}

func (c *Controller) releasedRecords(ctx context.Context) ([]store.ReleasedContainer, error) {
	rs, ok := c.store.(handoffRecordStore)
	if !ok {
		return nil, nil
	}
	recorded, err := rs.ListReleasedContainers(ctx, c.serviceName)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errReleasedRecord, err)
	}
	return recorded, nil
}

// lastGood swaps an unsettled candidate about to be stopped for the stopped release it took over from,
// so a failure goes back to what last served and not to a release that never did.
func (c *Controller) lastGood(ctx context.Context, target string, toStop, all []docker.ContainerState) ([]docker.ContainerState, error) {
	recorded, err := c.releasedRecords(ctx)
	if err != nil {
		return nil, err
	}
	open := make(map[string]bool, len(recorded))
	for _, rc := range recorded {
		open[rc.ContainerID] = true
	}
	var out []docker.ContainerState
	add := func(cs docker.ContainerState) {
		if !slices.ContainsFunc(out, func(o docker.ContainerState) bool { return o.ID == cs.ID }) {
			out = append(out, cs)
		}
	}
	for _, cs := range toStop {
		names := strings.Split(cs.Labels[releasedLabelKey], ",")
		found := false
		for _, prev := range all {
			if open[prev.ID] && prev.Name != target && slices.Contains(names, prev.Name) {
				add(prev)
				found = true
			}
		}
		if !found {
			add(cs)
		}
	}
	return out, nil
}

// settleReleased ends the handoff once the new release serves. A later failure is then its own, and
// never a reason to go back to a release that is only kept for a while.
func (c *Controller) settleReleased(ctx context.Context) {
	recorded, err := c.releasedRecords(ctx)
	if err == nil && len(recorded) > 0 {
		err = c.store.(handoffRecordStore).ForgetReleasedContainers(ctx, c.serviceName)
	}
	if err != nil {
		slog.Warn("reconcile: finished handoff not closed, retrying next pass", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

// checkUnsettled judges a running candidate whose handoff a dead process left open. It has to pass the
// deploy's own readiness gate, since a recheck treats an app without a readiness probe as ready.
// done false means it passed, or that no handoff is open.
func (c *Controller) checkUnsettled(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (out replicaOutcome, done bool, err error) {
	recorded, err := c.releasedRecords(ctx)
	if err != nil {
		return replicaOutcome{reason: handoffReason(err)}, true, err
	}
	if len(recorded) == 0 || desired.RunsToCompletion() {
		return replicaOutcome{}, false, nil
	}
	pending, started := false, c.startedAt(ctx, state, time.Now())
	unresolved := false
	if readiness := c.deployReadinessProbeFor(desired); readiness != nil {
		// An address that cannot be resolved yet says nothing about the app, so it waits out the budget.
		if _, terr := c.probeTarget(ctx, state, *readiness, desired.Port, desired.NodeID); terr != nil &&
			c.exitedCrash(ctx, state.Name) == nil && time.Since(started) < c.effectiveReadyBudget(desired) {
			pending, unresolved = true, true
		} else {
			pending, err = c.probeCandidate(ctx, state, desired, started)
		}
	} else if crash := c.exitedCrash(ctx, state.Name); crash != nil {
		err = crash
	}
	if err == nil && !pending {
		return replicaOutcome{}, false, nil
	}
	released, lerr := c.recordedReleased(ctx, target)
	if lerr != nil {
		return replicaOutcome{reason: handoffReason(lerr)}, true, errors.Join(err, lerr)
	}
	switch {
	// A deferred candidate is re-probed by probeCandidate, which fails an unresolved target at once.
	case pending && !unresolved && c.defersReadiness(desired):
		return c.deferCandidate(target, state, pendingCandidate{created: true, released: releasedIDs(released), firstSeen: started}), true, nil
	case pending:
		return replicaOutcome{reason: "RunningNotReady"}, true, fmt.Errorf("%q has not passed its readiness check yet", target)
	case len(released) == 0:
		return replicaOutcome{reason: readinessReason(err, "RunningNotReady")}, true, err
	}
	out, err = c.readinessVerdict(ctx, target, state, desired, true, released, err)
	return out, true, err
}

// gaveWay fails while candidate target may still run on data only one release can write, so the old
// release is not started beside it. The open record lets a later pass try again.
func (c *Controller) gaveWay(ctx context.Context, target string) error {
	if c.spreadDesired == nil || !c.holdsExclusiveData(ctx, c.spreadDesired) {
		return nil
	}
	state, err := c.runtime.InspectByName(ctx, target)
	if err != nil {
		return fmt.Errorf("the previous release stays stopped, it is unknown whether %q still runs: %w", target, err)
	}
	if state != nil && state.Running {
		return fmt.Errorf("the previous release stays stopped, %q could not be stopped and still uses its data", target)
	}
	return nil
}

// handoffFailed reports a takeover that could not begin. Without its record the deploy did not happen,
// so the attempt must not keep reading as succeeded.
func (c *Controller) handoffFailed(ctx context.Context, desired *store.DesiredService, err error) (replicaOutcome, error) {
	if errors.Is(err, errReleasedRecord) {
		c.recordRolloutFailure(ctx, desired, err)
	}
	return replicaOutcome{reason: handoffReason(err)}, err
}

func handoffReason(err error) string {
	var backoff *pinnedPortBackoffError
	var network *userNetworkError
	switch {
	case errors.As(err, &network):
		return createFailureReason(err)
	case !errors.As(err, &backoff):
		return "PinnedPortReleaseFailed"
	case backoff.hook != nil:
		return reasonPreDeployFailed
	default:
		return reasonPinnedPortWait
	}
}

// recordedReleased finds the stopped containers of the latest unsettled handoff on this node, for a
// pass that died after stopping them. Any other running container of the app means it is over.
func (c *Controller) recordedReleased(ctx context.Context, target string) ([]docker.ContainerState, error) {
	recorded, err := c.releasedRecords(ctx)
	if err != nil || len(recorded) == 0 {
		return nil, err
	}
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return nil, fmt.Errorf("list stopped releases of %s: %w", c.serviceName, err)
	}
	stopped := make(map[string]docker.ContainerState, len(all))
	for _, cs := range all {
		if cs.Name == target || !ownsContainer(c.serviceName, cs.Name) || !c.ownsInstance(cs) {
			continue
		}
		if cs.Running {
			return nil, nil
		}
		stopped[cs.ID] = cs
	}
	var out []docker.ContainerState
	var latest time.Time
	for _, rc := range recorded {
		cs, ok := stopped[rc.ContainerID]
		if !ok {
			continue
		}
		if len(out) > 0 && !rc.ReleasedAt.Equal(latest) {
			break
		}
		latest = rc.ReleasedAt
		out = append(out, cs)
	}
	return out, nil
}

func (c *Controller) forgetReleased(ctx context.Context, containerID string) {
	rs, ok := c.store.(handoffRecordStore)
	if !ok {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := rs.ForgetReleasedContainer(fctx, containerID); err != nil {
		slog.Warn("reconcile: record of a removed release not dropped", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}
