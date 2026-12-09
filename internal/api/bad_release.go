package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/badrelease"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/investigate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// badReleaseIssueLimit is the most error groups the store lists in one call.
const badReleaseIssueLimit = 200

// liveRelease is one window and every attempt that ran the same build in it.
type liveRelease struct {
	release  badrelease.Release
	digest   string
	attempts []string
}

// liveReleases turns attempts (newest first) into live windows, oldest first.
// A restart of the same build extends its window; a stop closes it. watchFailed marks releases that served.
func liveReleases(attempts []store.DeployAttempt, now time.Time, watchFailed map[string]bool) []liveRelease {
	// ref: fcdcd5d685a3
	var out []liveRelease
	open := false
	closeAt := func(at time.Time) {
		if open {
			out[len(out)-1].release.To, out[len(out)-1].release.Live = at, false
			open = false
		}
	}
	for _, a := range slices.Backward(attempts) {
		served := a.Status == store.DeployAttemptStatusSucceeded &&
			a.RolloutState != store.RolloutStateFailed && a.RolloutState != store.RolloutStateMismatch
		if !served && !watchFailed[a.ID] {
			continue
		}
		at := a.StartedAt
		if a.FinishedAt != nil {
			at = *a.FinishedAt
		}
		if a.Source == store.DeployAttemptSourceStop {
			closeAt(at)
			continue
		}
		if open {
			cur := &out[len(out)-1]
			if cur.release.Image == a.Image && cur.release.CommitSHA == a.CommitSHA && cur.digest == a.ImageDigest {
				cur.attempts = append(cur.attempts, a.ID)
				continue
			}
		}
		closeAt(at)
		out = append(out, liveRelease{
			release:  badrelease.Release{DeployID: a.ID, Image: a.Image, CommitSHA: a.CommitSHA, From: at, To: now, Live: true},
			digest:   a.ImageDigest,
			attempts: []string{a.ID},
		})
		open = true
	}
	return out
}

func (rt *Router) badReleaseThresholds(ctx context.Context) badrelease.Thresholds {
	s := rt.runtimeSettings
	return badrelease.Thresholds{
		MinWindow:             s.Duration(ctx, runtimesettings.KeyBadReleaseMinWindow),
		RatioPercent:          s.Int(ctx, runtimesettings.KeyBadReleaseRatioPercent),
		MinEvents:             s.Int(ctx, runtimesettings.KeyBadReleaseMinEvents),
		MinDailyIncrease:      s.Int(ctx, runtimesettings.KeyBadReleaseMinDailyIncrease),
		MinRequests:           s.Int(ctx, runtimesettings.KeyBadReleaseMinRequests),
		MinErrorPointIncrease: s.Int(ctx, runtimesettings.KeyBadReleaseMinErrorPointIncrease),
		MinLatencyIncrease:    s.Duration(ctx, runtimesettings.KeyBadReleaseMinLatencyIncrease),
	}
}

// restartSignal returns nil when nothing was collected for the window, so an
// expired window never reads as zero restarts.
func (rt *Router) restartSignal(ctx context.Context, app string, from, to time.Time) (*badrelease.Count, bool) {
	if rt.telemetry == nil || !to.After(from) {
		return nil, false
	}
	res := resourceIDForApp(app)
	restarts, err := rt.telemetry.QueryMetrics(ctx, res, telemetry.MetricContainerRestartCount, from, to)
	if err != nil {
		rt.logger.Warn("api: bad release: restart query failed", slog.String("name", app), slog.String("error", err.Error()))
		return nil, false
	}
	covered, err := rt.telemetry.QueryMetrics(ctx, res, metricCPU, from, to)
	if err != nil {
		rt.logger.Warn("api: bad release: coverage query failed", slog.String("name", app), slog.String("error", err.Error()))
		return nil, false
	}
	var first, last time.Time
	for _, s := range covered {
		if first.IsZero() || s.Timestamp.Before(first) {
			first = s.Timestamp
		}
		if s.Timestamp.After(last) {
			last = s.Timestamp
		}
	}
	var n float64
	for _, s := range restarts {
		if s.Count > 0 {
			n += s.Sum
		} else {
			n += s.Value
		}
	}
	span := last.Sub(first)
	if span < to.Sub(from)/2 {
		// Mostly uncollected: zero restarts proves nothing. A crash loop leaves
		// few usage samples, so seen restarts cover the whole window.
		if len(restarts) == 0 {
			return nil, false
		}
		span = to.Sub(from)
	}
	loop := slices.ContainsFunc(investigate.RestartEvents(restarts, investigateRestartGap), func(e investigate.Event) bool {
		return e.Severity == investigate.SeverityCritical
	})
	return badrelease.NewCount(n, span), loop
}

func (rt *Router) trafficSignal(ctx context.Context, app string, from, to time.Time) *badrelease.Traffic {
	if rt.telemetry == nil || !to.After(from) {
		return nil
	}
	sum, err := telemetry.SummarizeRequests(ctx, rt.telemetry, app, to.Sub(from), to)
	if err != nil {
		rt.logger.Warn("api: bad release: request query failed", slog.String("name", app), slog.String("error", err.Error()))
	}
	if !sum.HasTraffic {
		return nil
	}
	return &badrelease.Traffic{Requests: sum.Requests, ErrorRate5xx: sum.ErrorRate5xx, P95Ms: sum.P95Ms}
}

// newErrorGroups returns when each error group was first seen, or nil with a
// reason when error tracking cannot answer for these windows.
func (rt *Router) newErrorGroups(ctx context.Context, app string, since time.Time) ([]time.Time, string) {
	if rt.errTrack.store == nil {
		return nil, "Error tracking is off, so error groups are not compared."
	}
	issues, err := rt.errTrack.store.ListErrorIssues(ctx, telemetry.ErrorFilter{ResourceID: resourceIDForApp(app), Since: since, Limit: badReleaseIssueLimit})
	switch {
	case err != nil:
		rt.logger.Warn("api: bad release: error group query failed", slog.String("name", app), slog.String("error", err.Error()))
		return nil, "Error groups could not be read, so they are not compared."
	case len(issues) == 0:
		return nil, "This app has reported no errors in these windows, so error groups are not compared."
	case len(issues) >= badReleaseIssueLimit:
		return nil, "There are too many error groups to count them per release, so they are not compared."
	}
	seen := make([]time.Time, 0, len(issues))
	for _, i := range issues {
		seen = append(seen, time.Unix(0, i.FirstSeenNs))
	}
	return seen, ""
}

// attemptSignals reads the stored exit and watch verdict of a window's attempts.
func (rt *Router) attemptSignals(ctx context.Context, app string, ids []string, s *badrelease.Signals) error {
	for _, id := range ids {
		if rt.deployExits != nil {
			exit, err := rt.deployExits.GetDeployExit(ctx, app, id)
			if err != nil {
				return err
			}
			s.OOMKilled = s.OOMKilled || (exit != nil && exit.OOMKilled)
		}
		if rt.deployGate == nil {
			continue
		}
		events, err := rt.deployGate.ListGateEvents(ctx, id)
		if err != nil {
			return err
		}
		for _, e := range events {
			if e.Phase == deploysafety.PhaseWatch && e.Status == deploysafety.StatusFailed {
				s.Unhealthy = secretmask.Mask(e.Reason)
			}
		}
	}
	return nil
}

// watchFailed returns the failed attempts that tripped the post-deploy watch, so they did take traffic.
func (rt *Router) watchFailed(ctx context.Context, attempts []store.DeployAttempt) (map[string]bool, error) {
	out := map[string]bool{}
	if rt.deployGate == nil {
		return out, nil
	}
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusFailed {
			continue
		}
		events, err := rt.deployGate.ListGateEvents(ctx, a.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			if e.Phase == deploysafety.PhaseWatch && e.Status == deploysafety.StatusFailed {
				out[a.ID] = true
			}
		}
	}
	return out, nil
}

func (rt *Router) findBadRelease(ctx context.Context, app string, now time.Time) (badrelease.Report, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return badrelease.Report{}, err
	}
	tripped, err := rt.watchFailed(ctx, attempts)
	if err != nil {
		return badrelease.Report{}, err
	}
	live := liveReleases(attempts, now, tripped)
	if n := rt.runtimeSettings.Int(ctx, runtimesettings.KeyBadReleaseCount); n > 0 && len(live) > n {
		live = live[len(live)-n:]
	}

	var notes []string
	if rt.telemetry == nil {
		notes = append(notes, "Telemetry is off, so restarts and requests are not compared.")
	}
	var groups []time.Time
	var errorCutoff time.Time
	if len(live) > 0 {
		var note string
		groups, note = rt.newErrorGroups(ctx, app, live[0].release.From)
		if note != "" {
			notes = append(notes, note)
		}
		// Error groups older than the log retention are swept, so older windows have no data.
		errorCutoff = now.Add(-rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogsRetention))
	}
	settle := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBadReleaseSettle)

	releases := make([]badrelease.Release, 0, len(live))
	for _, l := range live {
		r := l.release
		r.Signals.Restarts, r.Signals.CrashLoop = rt.restartSignal(ctx, app, r.From, r.To)
		r.Signals.Traffic = rt.trafficSignal(ctx, app, r.From.Add(settle), r.To)
		if groups != nil && !r.From.Before(errorCutoff) {
			var n float64
			for _, at := range groups {
				if !at.Before(r.From) && at.Before(r.To) {
					n++
				}
			}
			r.Signals.NewErrorGroups = badrelease.NewCount(n, r.To.Sub(r.From))
		}
		r.Signals.FailedDeploys = failedDeploysIn(attempts, tripped, r)
		if err := rt.attemptSignals(ctx, app, l.attempts, &r.Signals); err != nil {
			return badrelease.Report{}, err
		}
		releases = append(releases, r)
	}
	rep := badrelease.Judge(app, releases, rt.badReleaseThresholds(ctx))
	rep.Notes = append(rep.Notes, notes...)
	return rep, nil
}

func (rt *Router) handleFindBadRelease(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: bad release: load app failed", err, slog.String("name", name))
			return
		}
		if rt.appGroups != nil {
			services, err := rt.appGroups.ListServicesByApp(r.Context(), name)
			if err != nil {
				rt.internalError(w, "api: bad release: list services failed", err, slog.String("name", name))
				return
			}
			if len(services) > 0 {
				writeError(w, http.StatusBadRequest, "this app has several services, ask for one of them by name, for example "+services[0].Name)
				return
			}
		}
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	rep, err := rt.findBadRelease(r.Context(), name, time.Now().UTC())
	if err != nil {
		rt.internalError(w, "api: bad release failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// failedDeploysIn counts the failed attempts that belong to one release window.
// A watch-tripped attempt went live as its own release, so it counts there, not against the release it replaced.
func failedDeploysIn(attempts []store.DeployAttempt, tripped map[string]bool, r badrelease.Release) int {
	n := 0
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusFailed {
			continue
		}
		if tripped[a.ID] {
			if a.ID == r.DeployID {
				n++
			}
		} else if !a.StartedAt.Before(r.From) && a.StartedAt.Before(r.To) {
			n++
		}
	}
	return n
}
