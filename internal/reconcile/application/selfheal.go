package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons stored on a self-heal event and shown on the app timeline.
const (
	healContainerMissing = "container_missing"
	healContainerStopped = "container_stopped"
	healImageDrift       = "image_drift"
	healConfigDrift      = "config_drift"
	healLivenessFailed   = "liveness_failed"
	healStartupFailed    = "startup_failed"
)

// reasonDriftRepairDisabled is the condition reason while selfHeal is off and a repair was due.
const reasonDriftRepairDisabled = "DriftRepairDisabled"

// selfHealOff is true when the app, its operator or the instance default turned repairs off.
func (c *Controller) selfHealOff(desired *store.DesiredService) bool {
	// ref: 6c5d8cab6509
	var h *store.ServiceHealth
	if desired != nil {
		h = desired.Health
	}
	enabled, _ := store.ResolveSelfHeal(h, !c.health().SelfHealOffByDefault)
	return !enabled
}

// selfHealState keeps the in-memory loop guards and opt-out transition marks.
type selfHealState struct {
	mu sync.Mutex
	// imageRepaired maps a container name to the image ID it was last recreated for.
	imageRepaired map[string]string
	// disabledNoted maps a container name to the reason already announced while selfHeal is off.
	disabledNoted map[string]string
}

// imageRepairDue is true once per container and wanted image, so a tag that keeps resolving
// elsewhere cannot make the reconciler recreate the container on every pass.
func (c *Controller) imageRepairDue(target, want string) bool {
	c.heal.mu.Lock()
	defer c.heal.mu.Unlock()
	return c.heal.imageRepaired[target] != want
}

func (c *Controller) markImageRepaired(target, want string) {
	c.heal.mu.Lock()
	defer c.heal.mu.Unlock()
	if c.heal.imageRepaired == nil {
		c.heal.imageRepaired = map[string]string{}
	}
	c.heal.imageRepaired[target] = want
}

// noteRepairDisabled writes one event when a repair first becomes due while selfHeal is off.
func (c *Controller) noteRepairDisabled(ctx context.Context, target, reason, would string) {
	c.heal.mu.Lock()
	if c.heal.disabledNoted[target] == reason {
		c.heal.mu.Unlock()
		return
	}
	if c.heal.disabledNoted == nil {
		c.heal.disabledNoted = map[string]string{}
	}
	c.heal.disabledNoted[target] = reason
	c.heal.mu.Unlock()
	c.addHealEvent(ctx, "Self-heal skipped: turned off for this app", reason+": would "+would)
}

// clearRepairDisabled re-arms the transition event once target needs no repair.
func (c *Controller) clearRepairDisabled(target string) {
	c.heal.mu.Lock()
	defer c.heal.mu.Unlock()
	delete(c.heal.disabledNoted, target)
}

// recordSelfHeal stores one timeline event for a repair the reconciler just made.
func (c *Controller) recordSelfHeal(ctx context.Context, reason, detail string) {
	c.addHealEvent(ctx, "Self-heal: "+strings.ReplaceAll(reason, "_", " "), reason+": "+detail)
}

func (c *Controller) addHealEvent(ctx context.Context, title, detail string) {
	adder, ok := c.store.(appEventAdder)
	if !ok {
		return
	}
	ev := store.AppEvent{AppName: c.serviceName, Kind: store.AppEventSelfHeal, Actor: "reconciler", Title: title, Detail: detail}
	if err := adder.AddAppEvent(ctx, ev); err != nil {
		slog.Warn("reconcile: record self-heal event failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

// holdRepair runs before a repair removes a container. It stops the repair when the app turned
// selfHeal off, or when the replacement could not get its networks: the caller returns both as is.
func (c *Controller) holdRepair(ctx context.Context, target string, desired *store.DesiredService, reason, would string) (replicaOutcome, error) {
	if !c.selfHealOff(desired) {
		if reason == healContainerStopped { // a restart keeps the container and its networks
			return replicaOutcome{}, nil
		}
		if err := c.ensureUserNetworks(ctx, desired); err != nil {
			return replicaOutcome{reason: "EnsureNetworkFailed"}, fmt.Errorf("keep %q as it is: %w", target, err)
		}
		return replicaOutcome{}, nil
	}
	c.noteRepairDisabled(ctx, target, reason, would)
	return replicaOutcome{reason: reasonDriftRepairDisabled}, errors.New("self-heal is off for this app, so " + target + " was left alone; it would " + would)
}

// wasServing is true when the release imageID names ran healthy before, so a missing or
// stopped container is a failure to repair and not a first deploy.
func (c *Controller) wasServing(ctx context.Context, imageID string, desired *store.DesiredService) bool {
	if imageID == "" {
		return false
	}
	mark := c.provenMark(ctx)
	return mark != "" && !strings.HasPrefix(mark, pendingMark) && strings.HasPrefix(mark, staticFingerprint(imageID, desired)+"/")
}

// wantedImageID is the image ID a fresh container would run, "" when unknown.
func (c *Controller) wantedImageID(ctx context.Context, desired *store.DesiredService) string {
	if id, err := c.expectedImageID(ctx, desired); err == nil && id != "" {
		return id
	}
	if inspector, ok := c.runtime.(docker.ImageInspector); ok {
		if id, err := inspector.InspectImageID(ctx, desired.Image); err == nil {
			return id
		}
	}
	return ""
}

// imageDrifted is true when a running container holds a known image other than the one the
// deploy resolves to.
func (c *Controller) imageDrifted(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) (string, bool) {
	if state == nil || !state.Running || state.ImageID == "" {
		return "", false
	}
	want, err := c.expectedImageID(ctx, desired)
	if err != nil || want == "" || want == state.ImageID {
		return "", false
	}
	return want, true
}

// repairImageDrift recreates a container that runs other content than desired. Once per
// wanted image, so a moved tag keeps the ImageDigestMismatch verdict instead of looping.
func (c *Controller) repairImageDrift(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (bool, replicaOutcome, error) {
	want, drifted := c.imageDrifted(ctx, state, desired)
	if !drifted || !c.imageRepairDue(target, want) {
		return false, replicaOutcome{}, nil
	}
	if out, err := c.holdRepair(ctx, target, desired, healImageDrift, "recreate it on "+shortID(want)); err != nil {
		return false, out, err
	}
	if state.Running {
		_ = c.stopContainer(ctx, state.ID)
	}
	if err := c.removeContainer(ctx, state.ID); err != nil {
		return false, replicaOutcome{reason: "ImageDriftRecreateFailed"}, fmt.Errorf("remove %q to run the deployed image: %w", target, err)
	}
	c.markImageRepaired(target, want)
	c.recordSelfHeal(ctx, healImageDrift, fmt.Sprintf("recreated %s: it ran %s, the deploy resolves to %s", target, shortID(state.ImageID), shortID(want)))
	return true, replicaOutcome{}, nil
}
