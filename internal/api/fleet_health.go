package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

const (
	fleetHealthUp       = "up"
	fleetHealthDegraded = "degraded"
	fleetHealthDown     = "down"
	fleetHealthStopped  = "stopped"
	fleetHealthUnknown  = "unknown"

	fleetMarkerDeploy       = "deploy"
	fleetMarkerDeployFailed = "deploy_failed"
	fleetMarkerAlert        = "alert"

	// An alert that fired this long before the window can still colour it.
	fleetHealthAlertLookback = 7 * 24 * time.Hour
	fleetHealthHistoryPages  = 20
	fleetHealthHistoryPage   = 500
	fleetHealthEventsPerApp  = 500
)

// fleetHealthWindows maps each window to its length and bucket size.
var fleetHealthWindows = map[string]struct{ span, bucket time.Duration }{
	"24h": {24 * time.Hour, 30 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 3 * time.Hour},
}

type fleetHealthMarker struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	ID    string    `json:"id"`
	Label string    `json:"label,omitempty"`
}

type fleetHealthApp struct {
	Name    string              `json:"name"`
	Buckets []string            `json:"buckets"`
	Markers []fleetHealthMarker `json:"markers"`
}

type fleetHealthResponse struct {
	Window        string           `json:"window"`
	Since         time.Time        `json:"since"`
	Until         time.Time        `json:"until"`
	BucketSeconds int              `json:"bucket_seconds"`
	Apps          []fleetHealthApp `json:"apps"`
	Truncated     bool             `json:"truncated"`
}

type fleetHealthDeploySource interface {
	ListDeployAttemptsLightByService(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error)
}

// fleetHealthSpan is a stretch of one status; an instant has to equal from.
type fleetHealthSpan struct {
	from, to time.Time
	status   string
}

var fleetHealthRank = map[string]int{
	fleetHealthUp: 0, fleetHealthUnknown: 1, fleetHealthStopped: 2, fleetHealthDegraded: 3, fleetHealthDown: 4,
}

// fleetAlertStatus is the colour a firing alert gives an app; "" leaves it unchanged.
func fleetAlertStatus(kind, severity string) string {
	// ref: 9db1999b0292
	switch alerting.Kind(kind) {
	case alerting.KindCrashloop, alerting.KindDomainNotResolving:
		return fleetHealthDown
	case alerting.KindCertExpiry, alerting.KindCertExpiring, alerting.KindCertRenewalStalled,
		alerting.KindParkedDomainCertExpiry, alerting.KindDomainRegistrationExpiry, alerting.KindPatchStatus,
		alerting.KindScheduledTaskFailure, alerting.KindScheduledTaskMissed, alerting.KindScheduledTaskRunningLong:
		return ""
	}
	if severity == string(alerting.SeverityCritical) {
		return fleetHealthDown
	}
	return fleetHealthDegraded
}

func fleetHealthBuckets(since time.Time, bucket time.Duration, n int, knownFrom time.Time, spans []fleetHealthSpan) []string {
	out := make([]string, n)
	for i := range out {
		start := since.Add(time.Duration(i) * bucket)
		end := start.Add(bucket)
		status := fleetHealthUp
		if knownFrom.IsZero() || !end.After(knownFrom) {
			status = fleetHealthUnknown
		}
		for _, s := range spans {
			instant := s.to.Equal(s.from)
			overlaps := s.from.Before(end) && (s.to.After(start) || (instant && !s.from.Before(start)))
			if overlaps && fleetHealthRank[s.status] > fleetHealthRank[status] {
				status = s.status
			}
		}
		out[i] = status
	}
	return out
}

// handleFleetHealth handles GET /api/v1/fleet/health. "up" means no alert,
// restart or stop was recorded, not that a probe answered.
func (rt *Router) handleFleetHealth(w http.ResponseWriter, r *http.Request) {
	window := cmp.Or(r.URL.Query().Get("window"), "24h")
	size, ok := fleetHealthWindows[window]
	if !ok {
		writeError(w, http.StatusBadRequest, "window must be 24h or 7d")
		return
	}
	canSee, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: fleet health: visibility", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: fleet health: list apps", err)
		return
	}
	var names []string
	suspended := map[string]bool{}
	for _, s := range svcs {
		if canSee(s.Name) && !store.IsCanaryService(s.Name) {
			names = append(names, s.Name)
			suspended[s.Name] = s.Suspended
		}
	}
	slices.Sort(names)

	now := time.Now().UTC()
	out := fleetHealthResponse{
		Window: window, Since: now.Add(-size.span), Until: now,
		BucketSeconds: int(size.bucket / time.Second), Apps: []fleetHealthApp{},
	}
	if limit := rt.batchMetricsMax(r.Context()); len(names) > limit {
		names, out.Truncated = names[:limit], true
	}
	if len(names) == 0 {
		writeJSON(w, http.StatusOK, out)
		return
	}

	spans := map[string][]fleetHealthSpan{}
	markers := map[string][]fleetHealthMarker{}
	knownFrom := map[string]time.Time{}

	if src, ok := rt.deployAttempts.(fleetHealthDeploySource); ok {
		byApp, err := src.ListDeployAttemptsLightByService(r.Context(), names)
		if err != nil {
			rt.internalError(w, "api: fleet health: deploys", err)
			return
		}
		for name, attempts := range byApp {
			for _, a := range attempts {
				if a.Status == store.DeployAttemptStatusSucceeded {
					if first, seen := knownFrom[name]; !seen || a.StartedAt.Before(first) {
						knownFrom[name] = a.StartedAt
					}
				}
				if a.StartedAt.Before(out.Since) {
					continue
				}
				kind := fleetMarkerDeploy
				if a.Status == store.DeployAttemptStatusFailed {
					kind = fleetMarkerDeployFailed
				}
				markers[name] = append(markers[name], fleetHealthMarker{At: a.StartedAt.UTC(), Kind: kind, ID: a.ID})
			}
		}
	}

	if err := rt.fleetHealthAlerts(r, names, out.Since, now, spans, markers); err != nil {
		rt.internalError(w, "api: fleet health: alerts", err)
		return
	}
	if err := rt.fleetHealthEvents(r.Context(), names, suspended, now, spans); err != nil {
		rt.internalError(w, "api: fleet health: events", err)
		return
	}

	n := int(size.span / size.bucket)
	for _, name := range names {
		m := markers[name]
		if m == nil {
			m = []fleetHealthMarker{}
		}
		slices.SortFunc(m, func(a, b fleetHealthMarker) int { return a.At.Compare(b.At) })
		out.Apps = append(out.Apps, fleetHealthApp{
			Name:    name,
			Buckets: fleetHealthBuckets(out.Since, size.bucket, n, knownFrom[name], spans[name]),
			Markers: m,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// fleetHealthAlerts turns fired and resolved history rows into spans and markers.
func (rt *Router) fleetHealthAlerts(r *http.Request, names []string, since, now time.Time, spans map[string][]fleetHealthSpan, markers map[string][]fleetHealthMarker) error {
	if rt.alertNoise == nil {
		return nil
	}
	f := alerting.HistoryFilter{Apps: names, Since: since.Add(-fleetHealthAlertLookback), Limit: fleetHealthHistoryPage}
	var rows []alerting.HistoryEntry
	for range fleetHealthHistoryPages {
		page, err := rt.alertNoise.ListHistory(r.Context(), f)
		if err != nil {
			return err
		}
		rows = append(rows, page...)
		if len(page) < f.Limit {
			break
		}
		last := page[len(page)-1].At
		f.Before = &last
	}
	_, restricted := rt.restrictedAgent(r)
	hidden := map[string]bool{}
	type key struct{ app, rule, resource string }
	open := map[key]fleetHealthSpan{}
	// Rows come newest first; replay them oldest first.
	for i := len(rows) - 1; i >= 0; i-- {
		e := rows[i]
		if e.App == "" || e.RuleKind == attentionInboxRuleKind || e.ResourceID == alerting.LogScopeResource {
			continue
		}
		if e.Event != alerting.EventFired && e.Event != alerting.EventResolved {
			continue
		}
		if restricted {
			hide, err := rt.agentHidesAlertEntry(r.Context(), e, hidden)
			if err != nil {
				return err
			}
			if hide {
				continue
			}
		}
		k := key{e.App, e.RuleID, e.ResourceID}
		span, firing := open[k]
		switch {
		case e.Event == alerting.EventFired && !firing:
			open[k] = fleetHealthSpan{from: e.At, status: fleetAlertStatus(e.RuleKind, e.Severity)}
			if !e.At.Before(since) {
				markers[e.App] = append(markers[e.App], fleetHealthMarker{At: e.At.UTC(), Kind: fleetMarkerAlert, ID: e.ID, Label: e.RuleName})
			}
		case e.Event == alerting.EventResolved && firing:
			span.to = e.At
			if span.status != "" {
				spans[e.App] = append(spans[e.App], span)
			}
			delete(open, k)
		}
	}
	for k, span := range open {
		span.to = now
		if span.status != "" {
			spans[k.app] = append(spans[k.app], span)
		}
	}
	return nil
}

// fleetHealthEvents adds restarts (degraded) and the stretches an app was asleep or suspended.
func (rt *Router) fleetHealthEvents(ctx context.Context, names []string, suspended map[string]bool, now time.Time, spans map[string][]fleetHealthSpan) error {
	events := rt.appEvents()
	if events == nil {
		return nil
	}
	restarts, err := events.ListRecentAppEvents(ctx, names, store.AppEventRestart, fleetHealthEventsPerApp)
	if err != nil {
		return err
	}
	for app, list := range restarts {
		for _, e := range list {
			spans[app] = append(spans[app], fleetHealthSpan{from: e.CreatedAt, to: e.CreatedAt, status: fleetHealthDegraded})
		}
	}
	changes := map[string][]store.AppEvent{}
	for _, kind := range []string{store.AppEventSlept, store.AppEventWoke, store.AppEventSuspend, store.AppEventResume} {
		byApp, err := events.ListRecentAppEvents(ctx, names, kind, fleetHealthEventsPerApp)
		if err != nil {
			return err
		}
		for app, list := range byApp {
			changes[app] = append(changes[app], list...)
		}
	}
	for app, list := range changes {
		slices.SortFunc(list, func(a, b store.AppEvent) int { return a.CreatedAt.Compare(b.CreatedAt) })
		var from time.Time
		for _, e := range list {
			stop := e.Kind == store.AppEventSlept || e.Kind == store.AppEventSuspend
			switch {
			case stop && from.IsZero():
				from = e.CreatedAt
			case !stop && !from.IsZero():
				spans[app] = append(spans[app], fleetHealthSpan{from: from, to: e.CreatedAt, status: fleetHealthStopped})
				from = time.Time{}
			}
		}
		// A missed wake row must not leave a running app looking stopped.
		if !from.IsZero() && suspended[app] {
			spans[app] = append(spans[app], fleetHealthSpan{from: from, to: now, status: fleetHealthStopped})
		}
	}
	return nil
}
