package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudTokenDetail   = "the cloud drive sign-in expired or was revoked, reconnect the backup target"
	cloudTokenIdleWait = time.Hour
)

// StartCloudTokenWatch probes cloud drive sign-ins on a schedule, so a dead token shows before a backup fails.
func (rt *Router) StartCloudTokenWatch(ctx context.Context) {
	// ref: 85d8ceb46279
	if rt.backupTargets == nil || rt.backupTargetTester == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBackupCloudTokenCheckInterval)
	}
	footprint.AfterVar(ctx, 0, func(ctx context.Context) time.Duration {
		if d := every(ctx); d > 0 {
			return d
		}
		return cloudTokenIdleWait
	}, func(ctx context.Context) {
		if every(ctx) > 0 {
			rt.probeCloudTokens(ctx)
		}
	})
}

func (rt *Router) probeCloudTokens(ctx context.Context) {
	// Unattended, so it only reads: a tester that cannot do that is not run.
	checker, ok := rt.backupTargetTester.(backup.TargetConnTester)
	if !ok {
		return
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		rt.logger.Warn("api: cloud token watch: list targets failed", slog.String("error", err.Error()))
		return
	}
	for _, t := range targets {
		if backup.CloudProvider(t.Endpoint) == "" {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, backupTargetTestTimeout)
		_, err := checker.CheckTarget(probeCtx, t.ID)
		cancel()
		// Other failures (network, quota) say nothing about the sign-in, so the last answer stands.
		if err == nil || errors.Is(err, backup.ErrCloudAuth) {
			rt.recordCloudHealth(ctx, t.ID, err == nil)
		}
	}
}

func (rt *Router) recordCloudHealth(ctx context.Context, targetID string, ok bool) {
	mw, has := any(rt.apps).(connMetaWriter)
	if !has {
		return
	}
	ref := store.ConnectionRefBackupTarget + targetID
	cur, err := mw.GetConnectionMeta(ctx, ref)
	if err != nil && !errors.Is(err, store.ErrConnectionMetaNotFound) {
		rt.logger.Warn("api: cloud token watch: read health failed", slog.String("error", err.Error()))
		return
	}
	cur.Ref, cur.CheckedAt = ref, time.Now().UTC()
	cur.Health, cur.HealthDetail = connhub.HealthOK, ""
	if !ok {
		cur.Health, cur.HealthDetail = connhub.HealthNeedsReconnect, cloudTokenDetail
	}
	if err := mw.UpsertConnectionMeta(ctx, cur); err != nil {
		rt.logger.Warn("api: cloud token watch: store health failed", slog.String("error", err.Error()))
	}
}
