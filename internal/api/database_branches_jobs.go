package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const branchExpiryRuleID = "database-branch-expiry"

// WithBranchBackends enables the live branch clone with the engine dump and restore runners.
func WithBranchBackends(d dbbranch.Dumper, r dbbranch.Restorer) Option {
	return func(rt *Router) { rt.branchCloner = &routerBranchCloner{rt: rt, dumper: d, restorer: r} }
}

// routerBranchCloner builds the clone worker per run so it always sees the router's current stores.
type routerBranchCloner struct {
	rt       *Router
	dumper   dbbranch.Dumper
	restorer dbbranch.Restorer
}

func (c *routerBranchCloner) Run(ctx context.Context, b store.DatabaseBranch, engine string) error {
	cs, ok := c.rt.databases.(dbbranch.CloneStore)
	if !ok {
		return fmt.Errorf("api: branch clone: store has no branch support")
	}
	// Read before any data lands, so a failure never cleans up a database that replaced this one.
	d, err := c.rt.databases.GetDesiredDatabase(ctx, b.DatabaseName)
	if err != nil {
		merr := dbbranch.Move(context.WithoutCancel(ctx), cs, b.ID, b.State, dbbranch.StateFailed, "the branch database could not be read, nothing was copied", time.Now().UTC().Format(time.RFC3339))
		return errors.Join(fmt.Errorf("api: branch clone: load database: %w", err), merr)
	}
	w := &dbbranch.Cloner{
		Store: cs, Dumper: c.dumper, Restorer: c.restorer,
		WaitReady: c.rt.waitDatabaseReady,
		Teardown:  c.rt.TeardownBranchDatabase,
		Cleanup:   c.rt.branchInstanceCleanup(d.InstanceID),
		Container: databaseContainerName,
		Timeout: func(ctx context.Context) time.Duration {
			return c.rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout)
		},
		Log: c.rt.logger,
		MaxBytes: func(ctx context.Context) int64 {
			return int64(c.rt.runtimeSettings.Int(ctx, runtimesettings.KeyBranchesSlowPathMaxBytes))
		},
	}
	w.Mask, w.Rebuild = c.rt.maskBranchCopy, c.rt.rebuildMaskedCopy
	if m, ok := c.dumper.(branchMeasurer); ok {
		w.Count = m.Count
		w.MeasureSize = func(ctx context.Context, name string) (int64, error) {
			return m.Size(ctx, engine, databaseContainerName(name))
		}
	}
	return w.Run(ctx, b, engine)
}

type branchMeasurer interface {
	Size(ctx context.Context, engine, containerName string) (int64, error)
	Count(ctx context.Context, engine, containerName string) (int64, error)
}

// ParentSize measures the data directory of the parent database.
func (c *routerBranchCloner) ParentSize(ctx context.Context, engine, database string) (int64, error) {
	m, ok := c.dumper.(branchMeasurer)
	if !ok {
		return 0, nil
	}
	return m.Size(ctx, engine, databaseContainerName(database))
}

// SweepInFlightBranches runs at boot, when no copy can still be running. Anonymized rows are failed at any
// age because they may hold original values; other rows only once older than the clone timeout.
// Failed rows stay so the user sees why, and the expiry job removes them after branches.failed_retention.
func (rt *Router) SweepInFlightBranches(ctx context.Context) {
	es, ok := rt.databases.(dbbranch.ExpiryStore)
	if !ok {
		return
	}
	rows, err := es.ListAllDatabaseBranches(ctx)
	if err != nil {
		rt.logger.Warn("api: branch sweep: list failed", slog.String("error", err.Error()))
		return
	}
	limit := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout)
	now := time.Now().UTC()
	for _, b := range rows {
		masked := b.Mode == dbbranch.ModeAnonymized
		switch b.State {
		case dbbranch.StateRequested, dbbranch.StateCloning, dbbranch.StateMasking, dbbranch.StateCredentials, dbbranch.StateVerifying, dbbranch.StateResetting:
			t, perr := time.Parse(time.RFC3339, b.UpdatedAt)
			if !masked && (perr != nil || now.Sub(t) < limit) {
				continue
			}
			if err := dbbranch.Move(ctx, es, b.ID, b.State, dbbranch.StateFailed, "clone interrupted by a restart or timed out", now.Format(time.RFC3339)); err != nil {
				rt.logger.Warn("api: branch sweep: mark failed", slog.String("branch", b.DatabaseName), slog.String("error", err.Error()))
				continue
			}
			rt.auditBranch(ctx, nil, AuditActionDatabaseBranchFailed, map[string]any{"parent": b.ParentName, "branch": b.DatabaseName, "step": "boot_sweep"})
		case dbbranch.StateFailed:
			// A crash between the failed mark and the cleanup leaves the copy behind, so it is repeated.
		default:
			continue
		}
		if masked {
			if err := rt.cleanupSweptBranch(ctx, b); err != nil {
				rt.logger.Warn("api: branch sweep: remove masked copy failed", slog.String("branch", b.DatabaseName), slog.String("error", err.Error()))
			}
		}
	}
}

// cleanupSweptBranch removes a swept copy only while its row is still failed. The instance is read
// first, so a reset that lands after the row check is refused under the name lock.
func (rt *Router) cleanupSweptBranch(ctx context.Context, b store.DatabaseBranch) error {
	d, err := rt.databases.GetDesiredDatabase(ctx, b.DatabaseName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load database: %w", err)
	}
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return errors.New("store has no branch support")
	}
	cur, err := bs.GetDatabaseBranch(ctx, b.DatabaseName)
	if err != nil {
		return fmt.Errorf("load branch: %w", err)
	}
	if cur.ID != b.ID || cur.State != dbbranch.StateFailed {
		return nil
	}
	return rt.cleanupBranchInstance(ctx, b.DatabaseName, d.InstanceID)
}

// waitDatabaseReady polls the database reconciler's conditions until Ready; the context bounds the wait.
func (rt *Router) waitDatabaseReady(ctx context.Context, name string) error {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		conds, err := rt.deploys.GetConditions(ctx, databaseControllerName(name))
		if err != nil {
			return err
		}
		for _, c := range conds {
			if c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// StartBranchExpiry runs the expiry job. Settings are read live on every tick.
func (rt *Router) StartBranchExpiry(ctx context.Context) {
	es, ok := rt.databases.(dbbranch.ExpiryStore)
	if !ok {
		return
	}
	job := &dbbranch.ExpiryJob{
		Store: es,
		Policy: func(ctx context.Context) dbbranch.ExpiryPolicy {
			s := rt.runtimeSettings
			interval := s.Duration(ctx, runtimesettings.KeyBranchesExpiryInterval)
			return dbbranch.ExpiryPolicy{
				Enabled: s.Bool(ctx, runtimesettings.KeyBranchesEnabled), Interval: interval,
				Warning: s.Duration(ctx, runtimesettings.KeyBranchesExpiryWarning), FailedRetention: s.Duration(ctx, runtimesettings.KeyBranchesFailedRetention),
				Retry: 2 * interval, RequestedTimeout: s.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout),
				// A preview seed has its own deadline, so a live one is never collected.
				InFlightTimeout: max(s.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout), envDuration(envPreviewSeedTimeout, defaultPreviewSeedTimeout)) + 2*interval,
			}
		},
		Delete: func(ctx context.Context, b store.DatabaseBranch) error {
			if err := rt.TeardownBranchDatabase(ctx, b.DatabaseName); err != nil {
				return err
			}
			rt.AuditBranchExpired(ctx, b)
			return nil
		},
		Warn: rt.warnBranchExpiry,
		// The user never asked to keep a temporary copy, so turning branches off must not keep it.
		Always: func(b store.DatabaseBranch) bool { return isRehearsalBranch(b.DatabaseName) || isRefreshCopy(b) },
		Log:    rt.logger,
	}
	go func() {
		rt.SweepInFlightBranches(ctx)
		job.Run(ctx)
	}()
}

// warnBranchExpiry writes an inbox entry through the same history path the DNS watch uses.
func (rt *Router) warnBranchExpiry(ctx context.Context, b store.DatabaseBranch, expiresAt time.Time) {
	h, ok := rt.inbox.(dnsWatchHistory)
	if !ok || isRefreshCopy(b) {
		return
	}
	_ = h.RecordHistory(ctx, alerting.HistoryEntry{
		RuleID: branchExpiryRuleID, RuleName: "Database branch expiring", RuleKind: branchExpiryRuleID,
		ResourceID: "database-branch:" + b.DatabaseName + "@" + expiresAt.UTC().Format(time.RFC3339),
		Severity:   alerting.SeverityInfo, Event: alerting.EventResolved, Outcome: alerting.OutcomeSent,
		Detail: "Branch " + b.DatabaseName + " is deleted at " + expiresAt.UTC().Format(time.RFC3339) + ". Extend or protect it to keep it.",
	})
}
