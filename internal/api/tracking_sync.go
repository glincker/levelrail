package api

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tracking"
)

const (
	// trackingCountReleases is how many of a link's newest releases one error count looks at.
	trackingCountReleases = 50
	// trackingDefaultEnvironment names the environment of an app that is in none.
	trackingDefaultEnvironment = "production"
)

// StartTrackingSync reports finished deploys and counts the errors that first appeared after them. It reads the
// deploy history instead of hooking each deploy path, so a deploy survives a restart, and an outage of the server
// spends no try. A deploy is lost when the server refuses it tracking.max_attempts times or its history row is pruned first.
func (rt *Router) StartTrackingSync(ctx context.Context) {
	// ref: 981b113c3f10
	if rt.trackingRows == nil || rt.secrets == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingSyncInterval)
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) { rt.runTrackingSync(ctx, time.Now()) })
}

// trackingConn is one connection during a pass. Once down, nothing more is sent to it.
type trackingConn struct {
	row      store.TrackingConnection
	info     tracking.Info
	provider tracking.Provider
	err      error
	down     bool
}

type trackingTarget struct {
	link store.TrackingLink
	conn *trackingConn
}

func (rt *Router) runTrackingSync(ctx context.Context, start time.Time) {
	rows := rt.trackingRows
	warn := func(step string, err error) {
		rt.logger.Warn("api: error tracking sync: "+step, slog.String("error", err.Error()))
	}
	// A slow pass must not hand out leases and waits that are already over.
	began := time.Now()
	clock := func() time.Time { return start.Add(time.Since(began)) }
	if err := rt.sweepTrackingKeys(ctx); err != nil {
		warn("sweep keys", err)
	}
	links, err := rows.ListTrackingLinks(ctx)
	if err != nil {
		warn("list links", err)
		return
	}
	conns := map[string]*trackingConn{}
	targets := make(map[string]*trackingTarget, len(links))
	for _, l := range links {
		c := conns[l.ConnectionID]
		if c == nil {
			row, err := rows.GetTrackingConnection(ctx, l.ConnectionID)
			if err != nil {
				warn("load connection", err)
				continue
			}
			c = &trackingConn{row: row, down: row.RetryAt.After(start)}
			c.info, _ = tracking.Lookup(row.Provider)
			c.provider, c.err = rt.trackingProvider(ctx, row)
			conns[l.ConnectionID] = c
		}
		targets[l.ID] = &trackingTarget{link: l, conn: c}
	}
	if err := rows.ReleaseTrackingClaims(ctx, start); err != nil {
		warn("release claims", err)
		return
	}
	pending, err := rows.PendingTrackingReleases(ctx, start,
		rt.runtimeSettings.Limit(ctx, runtimesettings.KeyTrackingMaxAttempts), rt.runtimeSettings.Limit(ctx, runtimesettings.KeyTrackingPassLimit))
	if err != nil {
		warn("list deploys", err)
		return
	}
	for _, p := range pending {
		if t := targets[p.LinkID]; t != nil && !t.conn.down && ctx.Err() == nil {
			rt.reportTrackingRelease(ctx, t, p, clock)
		}
	}
	window := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingErrorWindow)
	for _, t := range targets {
		if t.conn.err == nil && t.conn.info.Errors && !t.conn.down && ctx.Err() == nil {
			rt.countTrackingErrors(ctx, t, clock(), window)
		}
	}
	if err := rows.PruneTrackingReleases(ctx); err != nil {
		warn("prune", err)
	}
}

// sweepTrackingKeys destroys sealed keys whose connection row is gone.
func (rt *Router) sweepTrackingKeys(ctx context.Context) error {
	names, err := rt.trackingRows.OrphanTrackingKeys(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := rt.secrets.DeleteAll(ctx, name); err != nil {
			return err
		}
	}
	return nil
}

// trackingBackoff is the wait after a number of failures in a row.
func (rt *Router) trackingBackoff(ctx context.Context, failures int) time.Duration {
	wait := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingRetryBase)
	longest := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingRetryMax)
	for i := 1; i < failures && wait < longest; i++ {
		wait *= 2
	}
	return min(wait, longest)
}

// noteTrackingCall records what a call says about the server. It reports true for an outage, which takes the
// connection out of this pass and of the next ones until its wait is over.
func (rt *Router) noteTrackingCall(ctx context.Context, c *trackingConn, callErr error, now time.Time) bool {
	outage := errors.Is(callErr, tracking.ErrUnavailable)
	if outage {
		c.down = true
	}
	// A call cut off by our own shutdown says nothing about the server.
	if ctx.Err() != nil || (!outage && c.row.Outages == 0) {
		return outage
	}
	outages, retryAt := 0, time.Time{}
	if outage {
		outages = c.row.Outages + 1
		retryAt = now.Add(rt.trackingBackoff(ctx, outages))
	}
	c.row.Outages, c.row.RetryAt = outages, retryAt
	if err := rt.trackingRows.SetTrackingConnectionOutage(ctx, c.row.ID, outages, retryAt); err != nil {
		rt.logger.Warn("api: error tracking sync: save outage", slog.String("error", err.Error()))
	}
	return outage
}

func (rt *Router) reportTrackingRelease(ctx context.Context, t *trackingTarget, p store.PendingTrackingRelease, clock func() time.Time) {
	version := p.CommitSHA
	if version == "" {
		version = p.DeployID
	}
	lease := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingClaimLease)
	claimed, err := rt.trackingRows.ClaimTrackingRelease(ctx, p, version, clock().Add(lease))
	if err != nil || !claimed {
		if err != nil {
			rt.logger.Warn("api: error tracking sync: claim deploy", slog.String("error", err.Error()))
		}
		return
	}
	environment := p.Environment
	if environment == "" {
		environment = trackingDefaultEnvironment
	}
	project := trackingProjectOf(t.link)
	outcome := store.TrackingOutcome{Status: store.TrackingReleaseSent, Attempts: p.Attempts + 1}
	outage := false
	err = t.conn.err
	if err == nil {
		err = t.conn.provider.MarkRelease(ctx, project, tracking.Release{
			Version: version, CommitSHA: p.CommitSHA, App: t.link.ServiceName, Environment: environment, FinishedAt: p.FinishedAt,
		})
		outage = rt.noteTrackingCall(ctx, t.conn, err, clock())
	}
	if err != nil {
		outcome.Status, outcome.Error = store.TrackingReleaseFailed, tracking.Message(err)
		if outage {
			// The wait is kept on the connection, so the deploy itself is due as soon as the server is.
			outcome.Attempts = p.Attempts
		} else {
			outcome.RetryAt = clock().Add(rt.trackingBackoff(ctx, outcome.Attempts))
		}
	}
	// Settled even during shutdown, so the claim does not have to run out first.
	if err := rt.trackingRows.FinishTrackingRelease(context.WithoutCancel(ctx), p, outcome); err != nil {
		rt.logger.Warn("api: error tracking sync: save deploy", slog.String("error", err.Error()))
	}
	// The first deploy after attaching proves once that events arrive.
	if err != nil || !t.conn.info.Projects || !t.link.EventCheckedAt.IsZero() {
		return
	}
	t.link.EventCheckedAt = time.Now().UTC()
	message := ""
	if err := t.conn.provider.SendTest(ctx, project); err != nil {
		message = tracking.Message(err)
	}
	if err := rt.trackingRows.SetTrackingLinkEvent(ctx, t.link.ID, message, t.link.EventCheckedAt); err != nil {
		rt.logger.Warn("api: error tracking sync: save event check", slog.String("error", err.Error()))
	}
}

// countTrackingErrors gives each recent release the errors first seen while it was the newest one.
func (rt *Router) countTrackingErrors(ctx context.Context, t *trackingTarget, now time.Time, window time.Duration) {
	releases, err := rt.trackingRows.ListTrackingReleases(ctx, t.link.ID, "", trackingCountReleases)
	if err != nil || len(releases) == 0 || now.Sub(releases[0].FinishedAt) > window {
		return
	}
	issues, err := t.conn.provider.NewIssues(ctx, trackingProjectOf(t.link))
	rt.noteTrackingCall(ctx, t.conn, err, now)
	if err != nil {
		rt.logger.Info("api: error tracking sync: read errors", slog.String("app", t.link.ServiceName), slog.String("error", err.Error()))
		return
	}
	var next time.Time
	for _, rel := range releases {
		if now.Sub(rel.FinishedAt) > window {
			return
		}
		if err := rt.trackingRows.SetTrackingReleaseErrors(ctx, t.link.ID, rel.DeployID, tracking.CountNew(issues, rel.FinishedAt, next), now); err != nil {
			rt.logger.Warn("api: error tracking sync: save errors", slog.String("error", err.Error()))
			return
		}
		next = rel.FinishedAt
	}
}
