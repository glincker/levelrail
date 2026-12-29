package application

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// RolloutRecorder stamps what is actually serving onto deploy history.
// *store.DB satisfies this structurally.
type RolloutRecorder interface {
	RecordRollout(ctx context.Context, serviceName, image, state, runningImageID string) error
	RecordRolloutFailure(ctx context.Context, serviceName, image, reason string) error
}

// WithRolloutRecorder records, per reconcile, whether the running
// containers match the deployed image. nil records nothing.
func WithRolloutRecorder(r RolloutRecorder) Option {
	return func(ctrl *Controller) {
		// A spread capture wins whatever the option order, so a sub never writes history itself.
		if !ctrl.capturing {
			ctrl.rollouts = r
		}
	}
}

// WithPreviousReleaseHold keeps the previous release's running containers
// for d after a blue-green or rolling cutover, as an instant rollback
// target and for routes still draining. 0 (the default) removes them at
// cutover.
func WithPreviousReleaseHold(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.previousReleaseHold = d }
}

// WithNextGraceHold extends the previous release hold to the end of a Next.js
// old asset grace window. until returns zero when the service has no open window.
// Only the newest previous release is ever held, so the extra cost is one copy.
func WithNextGraceHold(until func(service string, now time.Time) time.Time) Option {
	return func(ctrl *Controller) { ctrl.nextGraceUntil = until }
}

// NameImage is the image identity container names hash. A build's local
// image ID is folded in so rebuilding the same tag with new content gets a
// new container instead of silently keeping the old one.
func NameImage(svc store.DesiredService) string {
	return svc.ReleaseKey()
}

// imageMismatchError means a container runs different content than the
// desired image resolves to on its node.
type imageMismatchError struct {
	container, want, got string
}

func (e *imageMismatchError) Error() string {
	return fmt.Sprintf("container %s runs image %s but the deployed image resolves to %s; redeploy to converge", e.container, shortID(e.got), shortID(e.want))
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// expectedImageID is the local image ID desired content must run as, or ""
// when it cannot be known (an unpinned legacy tag, or a transport that
// cannot inspect images). Unknown means unverified, never mismatched.
func (c *Controller) expectedImageID(ctx context.Context, desired *store.DesiredService) (string, error) {
	if id := desired.LocalImageID(); id != "" {
		return id, nil
	}
	if docker.ImageDigestOf(desired.Image) == "" {
		return "", nil
	}
	if id, ok := c.imageIDs.get(c.imageNode, desired.Image); ok {
		return id, nil
	}
	inspector, ok := c.runtime.(docker.ImageInspector)
	if !ok {
		return "", nil
	}
	id, err := inspector.InspectImageID(ctx, desired.Image)
	if err != nil {
		return "", fmt.Errorf("inspect desired image: %w", err)
	}
	c.imageIDs.put(c.imageNode, desired.Image, id)
	return id, nil
}

// verifyImage fails when state is known to run content other than desired.
func (c *Controller) verifyImage(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	if state == nil || state.ImageID == "" {
		return nil
	}
	want, err := c.expectedImageID(ctx, desired)
	if err != nil || want == "" {
		return err
	}
	// A node with another image store type names the same sent image by another ID.
	if want != state.ImageID && state.Labels[docker.SourceImageLabel] != want {
		return &imageMismatchError{container: state.Name, want: want, got: state.ImageID}
	}
	return nil
}

func (c *Controller) recordRollout(ctx context.Context, desired *store.DesiredService, state, runningImageID string) {
	if c.rollouts == nil || (!c.capturing && !c.replicaIndexes.holdsPrimary()) {
		return
	}
	// Best effort: history annotation must never fail a reconcile.
	if err := c.rollouts.RecordRollout(ctx, c.serviceName, desired.Image, state, runningImageID); err != nil {
		slog.Warn("reconcile: rollout history write failed, history is incomplete", slog.String("service", c.serviceName), slog.String("image", desired.Image), slog.String("error", err.Error()))
	}
}

// restartRecoverer is the optional store hook that heals a restart row
// marked failed by an earlier slow pass once the container is ready.
type restartRecoverer interface {
	RecoverRestartRollout(ctx context.Context, serviceName, image string) error
}

func (c *Controller) recoverRestart(ctx context.Context, desired *store.DesiredService) {
	r, ok := c.rollouts.(restartRecoverer)
	if !ok {
		return
	}
	if err := r.RecoverRestartRollout(ctx, c.serviceName, desired.Image); err != nil {
		slog.Warn("reconcile: restart recovery write failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

// recordRolloutFailure corrects a deploy attempt's status once its
// container is confirmed to have never passed readiness (F-002): the
// attempt was recorded succeeded synchronously at trigger time, before
// this outcome was knowable.
func (c *Controller) recordRolloutFailure(ctx context.Context, desired *store.DesiredService, cause error) {
	c.noteWakeFailure(ctx, desired, cause.Error())
	if c.rollouts == nil || isQuietWake(ctx) || (!c.capturing && !c.replicaIndexes.holdsPrimary()) {
		return
	}
	if err := c.rollouts.RecordRolloutFailure(ctx, c.serviceName, desired.Image, cause.Error()); err != nil {
		slog.Warn("reconcile: rollout failure write failed, attempt may read as succeeded", slog.String("service", c.serviceName), slog.String("image", desired.Image), slog.String("error", err.Error()))
	}
}

// releaseOf is a container name without its replica suffix.
func releaseOf(name string) string {
	if i := strings.LastIndex(name, "-r"); i > 0 {
		if n, err := strconv.Atoi(name[i+2:]); err == nil && n > 0 && !strings.HasPrefix(name[i+2:], "+") {
			return name[:i]
		}
	}
	return name
}

// heldFilter returns the stale containers due for removal at now, and when
// the held previous release (if any) is due. A release's cutover is its
// replica 0's creation, so scaling up does not extend the window.
func (c *Controller) heldFilter(all []docker.ContainerState, targets []string, now time.Time) (due []docker.ContainerState, heldUntil time.Time) {
	return c.heldFilterFor(all, targets, now, c.previousReleaseHold)
}

// heldFilterFor is heldFilter with an explicit hold duration.
func (c *Controller) heldFilterFor(all []docker.ContainerState, targets []string, now time.Time, hold time.Duration) (due []docker.ContainerState, heldUntil time.Time) {
	firstCreated, lastCreated := releaseCreation(c.serviceName, all)
	var cutover time.Time
	for _, t := range firstCreated {
		if t.After(cutover) {
			cutover = t
		}
	}
	holdEnd := cutover.Add(hold)
	// An open Next.js asset grace window extends the hold of the newest previous release.
	if c.nextGraceUntil != nil && !cutover.IsZero() {
		if g := c.nextGraceUntil(c.serviceName, now); g.After(holdEnd) {
			holdEnd = g
		}
	}
	holding := !cutover.IsZero() && now.Before(holdEnd)
	currentBase := ""
	if len(targets) > 0 {
		currentBase = releaseOf(targets[0])
	}

	stale := c.filterStale(all, targets)
	newestPrevious := ""
	if holding {
		newestPrevious = newestRunningRelease(stale, lastCreated, currentBase, c.drain.previous(c.serviceName))
	}
	for _, cs := range stale {
		if newestPrevious != "" && cs.Running && releaseOf(cs.Name) == newestPrevious {
			continue
		}
		due = append(due, cs)
	}
	if newestPrevious != "" {
		heldUntil = holdEnd
	}
	return due, heldUntil
}

// releaseCreation maps each of service's releases to its cutover (replica 0's
// creation, else its earliest replica) and to its newest replica's creation.
func releaseCreation(service string, all []docker.ContainerState) (first, last map[string]time.Time) {
	first, last = map[string]time.Time{}, map[string]time.Time{}
	seenBase := map[string]bool{}
	for _, cs := range all {
		if !ownsContainer(service, cs.Name) {
			continue
		}
		rel := releaseOf(cs.Name)
		if cs.Name == rel {
			first[rel] = cs.Created
			seenBase[rel] = true
		} else if t, ok := first[rel]; !seenBase[rel] && (!ok || cs.Created.Before(t)) {
			first[rel] = cs.Created
		}
		if cs.Created.After(last[rel]) {
			last[rel] = cs.Created
		}
	}
	return first, last
}

// releaseNewer reports whether release a was created after b. Docker
// creation times have whole-second resolution, so a tie goes to serving
// (the release that served until the last cutover) before name order.
func releaseNewer(a, b string, created map[string]time.Time, serving string) bool {
	if !created[a].Equal(created[b]) {
		return created[a].After(created[b])
	}
	if a == serving || b == serving {
		return a == serving && b != serving
	}
	return a > b
}

// newestRunningRelease is the most recently created running release among
// stale other than currentBase, or "" when none runs.
func newestRunningRelease(stale []docker.ContainerState, lastCreated map[string]time.Time, currentBase, serving string) string {
	newest := ""
	for _, cs := range stale {
		rel := releaseOf(cs.Name)
		if !cs.Running || rel == currentBase {
			continue
		}
		if newest == "" || releaseNewer(rel, newest, lastCreated, serving) {
			newest = rel
		}
	}
	return newest
}

// supersededPrevious returns stale containers that are not part of the newest
// running previous release. While a desired release never becomes ready that
// release keeps serving, and older ones can only leak.
func (c *Controller) supersededPrevious(all []docker.ContainerState, targets []string) []docker.ContainerState {
	stale := c.filterStale(all, targets)
	serving := c.drain.previous(c.serviceName)
	lastCreated := map[string]time.Time{}
	newest := ""
	for _, cs := range stale {
		rel := releaseOf(cs.Name)
		if cs.Created.After(lastCreated[rel]) {
			lastCreated[rel] = cs.Created
		}
	}
	// Keep the newest running release; with none running keep the newest
	// stopped one so reviveLastReady still has something to restart.
	pick := func(runningOnly bool) string {
		best := ""
		for _, cs := range stale {
			rel := releaseOf(cs.Name)
			if runningOnly && !cs.Running {
				continue
			}
			if best == "" || releaseNewer(rel, best, lastCreated, serving) {
				best = rel
			}
		}
		return best
	}
	newest = pick(true)
	if newest == "" {
		newest = pick(false)
	}
	var out []docker.ContainerState
	for _, cs := range stale {
		if newest != "" && releaseOf(cs.Name) == newest {
			continue
		}
		out = append(out, cs)
	}
	return out
}

// pruneSupersededPrevious is the best-effort, level-triggered cleanup run when
// the desired release is not ready: it never touches the targets, the newest
// running previous release or one an open handoff may go back to.
func (c *Controller) pruneSupersededPrevious(ctx context.Context, targets []string) {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return
	}
	recorded, err := c.releasedRecords(ctx)
	if err != nil {
		return
	}
	due := slices.DeleteFunc(c.supersededPrevious(all, targets), func(cs docker.ContainerState) bool {
		return slices.ContainsFunc(recorded, func(rc store.ReleasedContainer) bool { return rc.ContainerID == cs.ID })
	})
	_ = c.removeContainers(ctx, due)
}

// supersededRelease is the newest running release other than name's own, the
// one the retire pass will hold. Label-only: a failed listing just omits it.
func (c *Controller) supersededRelease(ctx context.Context, name string) string {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return ""
	}
	own, best := releaseOf(name), ""
	var bestAt time.Time
	for _, cs := range all {
		rel := releaseOf(cs.Name)
		if !cs.Running || !ownsContainer(c.serviceName, cs.Name) || rel == own {
			continue
		}
		if best == "" || cs.Created.After(bestAt) {
			best, bestAt = rel, cs.Created
		}
	}
	return best
}
