package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ProvenReleaseStore remembers the release that passed the stability gate.
// *store.DB satisfies it.
type ProvenReleaseStore interface {
	SetProvenRelease(ctx context.Context, serviceName, fingerprint string) error
	ProvenRelease(ctx context.Context, serviceName string) (string, error)
}

// releaseFingerprint identifies what a container runs: image content, config
// and secret values. Fields that only route or schedule it are left out.
func (c *Controller) releaseFingerprint(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) string {
	// ref: ad9ec1f1a739
	d := *desired
	d.Suspended, d.EnvDirty, d.CheckRev, d.SkipRelease, d.IsTrial = false, false, false, false, false
	d.Rev, d.ProcessUpdate, d.Domains = 0, nil, nil
	d.ImageID, d.ImageIDRef, d.MaintenanceHold, d.ProjectID, d.EnvironmentID = "", "", "", "", ""
	d.LogDrain, d.PreviewEnvOverrides = nil, nil
	d.AutoRollbackOnCrashloop, d.AutoRollbackOnSLOBurn = false, ""
	secrets := map[string]string{}
	if c.secretResolver != nil && c.refuseReservedSecretOwner() == nil {
		for _, ref := range desired.SecretEnv {
			if ok, err := c.secretResolver.Exists(ctx, c.serviceName, ref.Name); err != nil || !ok {
				continue
			}
			value, err := c.secretResolver.Resolve(ctx, c.serviceName, ref.Name)
			if err != nil {
				return ""
			}
			secrets[ref.Name] = value
		}
	}
	raw, err := json.Marshal(struct {
		Desired store.DesiredService
		ImageID string
		Secrets map[string]string
	}{d, state.ImageID, store.AppEnvHashes(c.serviceName, nil, secrets)})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// recentlyWoken is true while a wake can still be converging.
func (c *Controller) recentlyWoken(ctx context.Context, desired *store.DesiredService) bool {
	if c.wakeWindow == nil {
		return false
	}
	a, err := c.wakeWindow.GetAppSleep(ctx, desired.Name)
	if err != nil || a.Sleeping || a.Since.IsZero() {
		return false
	}
	// Twice the budget: the verdict is read after the readiness wait has used its own.
	return time.Since(a.Since) <= 2*c.effectiveReadyBudget(desired)
}

// distrusted marks a release that succeeded but crashed after a wake: its
// deploy steps stay done, its next wake runs the stability window again.
const distrusted = "!"

func (c *Controller) provenMark(ctx context.Context) string {
	s, ok := c.gateRecorder.(ProvenReleaseStore)
	if !ok {
		return ""
	}
	mark, err := s.ProvenRelease(ctx, c.serviceName)
	if err != nil {
		return ""
	}
	return mark
}

// wokeReleased reports whether this container is a wake of the very release
// that already succeeded, so no deploy-only step or deploy record applies.
func (c *Controller) wokeReleased(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) bool {
	if !c.recentlyWoken(ctx, desired) {
		return false
	}
	mark := strings.TrimPrefix(c.provenMark(ctx), distrusted)
	return mark != "" && mark == c.releaseFingerprint(ctx, state, desired)
}

type quietWakeKey struct{}

// quietWake keeps a wake from writing to, or failing, the deploy that already succeeded.
func quietWake(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietWakeKey{}, true)
}

func isQuietWake(ctx context.Context) bool {
	quiet, _ := ctx.Value(quietWakeKey{}).(bool)
	return quiet
}

func (c *Controller) markProven(ctx context.Context, mark string) {
	s, ok := c.gateRecorder.(ProvenReleaseStore)
	if !ok || mark == "" {
		return
	}
	// Best effort: a lost mark only costs one slower wake.
	if err := s.SetProvenRelease(ctx, c.serviceName, mark); err != nil {
		slog.Warn("reconcile: proven release save failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

func (c *Controller) distrust(ctx context.Context) {
	if mark := c.provenMark(ctx); mark != "" && !strings.HasPrefix(mark, distrusted) {
		c.markProven(ctx, distrusted+mark)
	}
}

// distrustWokenRelease withdraws the fast path after a crash right after a wake.
func (c *Controller) distrustWokenRelease(ctx context.Context, desired *store.DesiredService) {
	if c.recentlyWoken(ctx, desired) {
		c.distrust(ctx)
	}
}

// gateNewContainer runs the stability gate for a created container, or only a
// liveness check when it wakes an already proven release.
func (c *Controller) gateNewContainer(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	fingerprint := c.releaseFingerprint(ctx, state, desired)
	if fingerprint != "" && c.provenMark(ctx) == fingerprint && c.recentlyWoken(ctx, desired) {
		var err error
		if c.deployReadinessProbeFor(desired) == nil {
			// Running is the only readiness here, so give an instant exit one tick to show.
			err = c.restartSettle(ctx, state.Name)
		} else if crash := c.exitedCrash(ctx, state.Name); crash != nil {
			err = crash
		}
		return err
	}
	if err := c.stabilityGate(ctx, state, desired); err != nil {
		return err
	}
	c.markProven(ctx, fingerprint)
	return nil
}
