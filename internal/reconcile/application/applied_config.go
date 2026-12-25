package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// AppliedConfigRecorder persists what a container was created with and when
// the held previous release is due. *store.DB satisfies this structurally.
type AppliedConfigRecorder interface {
	SaveAppliedConfig(ctx context.Context, c store.AppliedConfig) error
	SetPreviousReleaseHeldUntil(ctx context.Context, name string, until time.Time) error
}

// WithAppliedConfigRecorder records each new container's creation-time
// config, so the API can report pending changes. nil records nothing.
func WithAppliedConfigRecorder(r AppliedConfigRecorder) Option {
	return func(ctrl *Controller) { ctrl.applied = r }
}

// appliedSnapshot is the config a replica-0 container was just created with,
// nil for other replicas or when nothing records it.
func (c *Controller) appliedSnapshot(ctx context.Context, containerName string, desired *store.DesiredService) *store.AppliedConfig {
	if c.applied == nil || releaseOf(containerName) != containerName {
		return nil
	}
	literal := desired.Env
	secretValues := map[string]string{}
	var secretKeys []string
	if c.secretResolver != nil && c.refuseReservedSecretOwner() == nil {
		for _, ref := range desired.SecretEnv {
			exists, err := c.secretResolver.Exists(ctx, c.serviceName, ref.Name)
			if err != nil || !exists {
				continue
			}
			value, err := c.secretResolver.Resolve(ctx, c.serviceName, ref.Name)
			if err != nil {
				continue
			}
			secretValues[ref.Name] = value
			secretKeys = append(secretKeys, ref.Name)
		}
	}
	envHashes := store.AppEnvHashes(c.serviceName, literal, secretValues)
	for k, h := range store.VaultEnvHashes(c.serviceName, desired.VaultEnv) {
		envHashes[k] = h
		secretKeys = append(secretKeys, k)
	}
	fields := store.AppliedFields(*desired)
	fields[store.AppliedFieldSecretKeys] = strings.Join(secretKeys, ",")
	return &store.AppliedConfig{
		ServiceName: c.serviceName,
		Release:     containerName,
		EnvHashes:   envHashes,
		Fields:      fields,
	}
}

// holdApplied keeps snap until its container passes readiness, so a release
// that never went live is never reported as applied.
func (c *Controller) holdApplied(containerName string, snap *store.AppliedConfig) {
	if snap == nil {
		return
	}
	c.unconfirmedMu.Lock()
	defer c.unconfirmedMu.Unlock()
	if c.unconfirmed == nil {
		c.unconfirmed = map[string]*store.AppliedConfig{}
	}
	c.unconfirmed[containerName] = snap
}

// confirmApplied records containerName's held snapshot now that it is live.
// Best effort: it must never fail a reconcile.
func (c *Controller) confirmApplied(ctx context.Context, containerName string, desired *store.DesiredService) {
	c.unconfirmedMu.Lock()
	snap := c.unconfirmed[containerName]
	delete(c.unconfirmed, containerName)
	c.unconfirmedMu.Unlock()
	if c.applied == nil {
		return
	}
	// The stored candidate counts, not the snapshot in memory, which a control plane restart loses.
	if c.releasedStore != nil {
		promoted, err := c.releasedStore.PromoteReleased(ctx, c.serviceName, containerName, time.Now())
		if err != nil {
			// The candidate stays, so the next pass promotes it.
			slog.Warn("reconcile: released settings not promoted", slog.String("service", c.serviceName), slog.String("container", containerName), slog.String("error", err.Error()))
			return
		}
		if promoted {
			return
		}
	}
	if snap == nil {
		// Saved settings must not be recorded as what runs while they may still wait.
		if c.releasedErr == nil {
			c.backfillApplied(ctx, containerName, desired)
		}
		return
	}
	if snap.AppliedAt.IsZero() {
		snap.AppliedAt = time.Now()
	}
	save := c.applied.SaveAppliedConfig
	if snap.CopyHash != "" && c.releasedStore != nil {
		save = c.releasedStore.SaveRecreatedConfig
	}
	err := save(ctx, *snap)
	if err != nil {
		slog.Warn("reconcile: applied config save failed", slog.String("service", c.serviceName), slog.String("container", containerName), slog.String("error", err.Error()))
		c.unconfirmedMu.Lock()
		if _, ok := c.unconfirmed[containerName]; !ok {
			c.unconfirmed[containerName] = snap
		}
		c.unconfirmedMu.Unlock()
	}
}

// backfillApplied completes, once per container, a snapshot an older version
// took without the mount and port fields. Without them a later change to
// either would stay unseen until something else recreated the container.
func (c *Controller) backfillApplied(ctx context.Context, containerName string, desired *store.DesiredService) {
	b, ok := c.applied.(interface {
		BackfillAppliedFields(ctx context.Context, name, release string, fields map[string]string) error
	})
	if !ok || releaseOf(containerName) != containerName {
		return
	}
	c.unconfirmedMu.Lock()
	done := c.backfilled == containerName
	c.unconfirmedMu.Unlock()
	if done {
		return
	}
	if err := b.BackfillAppliedFields(ctx, c.serviceName, containerName, store.AppliedMountPortFields(*desired)); err != nil {
		slog.Warn("reconcile: applied config backfill failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		return
	}
	c.unconfirmedMu.Lock()
	c.backfilled = containerName
	c.unconfirmedMu.Unlock()
}

// recordHold publishes when the held previous release is due, writing only
// on change.
func (c *Controller) recordHold(ctx context.Context, until time.Time) {
	if c.applied == nil || until.Equal(c.lastHeldUntil) {
		return
	}
	if err := c.applied.SetPreviousReleaseHeldUntil(ctx, c.serviceName, until); err == nil {
		c.lastHeldUntil = until
	}
}
