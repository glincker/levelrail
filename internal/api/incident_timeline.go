package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	incidentChangeLabel = "changes before impact"
	incidentChangeNote  = "Entries are ordered by time only. None of them is shown to be a cause."

	phaseBeforeImpact   = "before_impact"
	phaseDuringIncident = "during_incident"

	changeKindDeploy  = "deploy"
	changeKindRestart = "restart"
	changeKindAlert   = "alert"
	changeKindAudit   = "audit"
	shortCommitLen    = 12
)

// incidentChangeStore reads the timeline sources from the read pool. *store.DB satisfies it.
type incidentChangeStore interface {
	ListIncidentDeploys(ctx context.Context, w store.IncidentWindow) ([]store.IncidentDeploy, error)
	ListIncidentRestarts(ctx context.Context, w store.IncidentWindow) ([]store.AppEvent, error)
	ListIncidentAuditChanges(ctx context.Context, w store.IncidentWindow) ([]store.AuditEntry, error)
}

type incidentChangeEntry struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Phase   string    `json:"phase"`
	App     string    `json:"app,omitempty"`
	Actor   string    `json:"actor,omitempty"`
	Summary string    `json:"summary"`
	Status  string    `json:"status,omitempty"`
	Ref     string    `json:"ref"`
}

type incidentChangeTimeline struct {
	IncidentID       string                `json:"incident_id"`
	Label            string                `json:"label"`
	Note             string                `json:"note"`
	Since            time.Time             `json:"since"`
	ImpactAt         time.Time             `json:"impact_at"`
	Until            time.Time             `json:"until"`
	Entries          []incidentChangeEntry `json:"entries"`
	Truncated        bool                  `json:"truncated"`
	TruncatedSources []string              `json:"truncated_sources"`
	AuditIncluded    bool                  `json:"audit_included"`
	AlertsIncluded   bool                  `json:"alerts_included"`
}

// incidentSight is what the caller could already read through each source route.
type incidentSight struct {
	// apps is nil when every app is readable; otherwise the exact allow list.
	apps []string
	// platformAlerts covers alert rows with no app, which can name databases and nodes.
	platformAlerts bool
	audit          bool
}

func (rt *Router) incidentSight(r *http.Request) (incidentSight, error) {
	// ref: 38f820a3e045
	abilities, policies, scope, err := rt.callerScope(r)
	if err != nil {
		return incidentSight{}, err
	}
	// teams.instance only keeps routes open; such a caller still has a narrowed resource view.
	instanceWide := !scope.restricted()
	out := incidentSight{audit: instanceWide && hasAbility(abilities, AbilityRoot)}
	if instanceWide && len(policies) == 0 {
		if hasAbility(abilities, AbilityRead) {
			out.platformAlerts = true
		} else {
			out.apps = []string{}
		}
		return out, nil
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return incidentSight{}, err
	}
	members, err := rt.serviceMembership(r.Context())
	if err != nil {
		return incidentSight{}, fmt.Errorf("list services: %w", err)
	}
	names := map[string]bool{}
	for _, m := range members {
		names[m.Name] = true
		if m.AppID != "" {
			names[m.AppID] = true
		}
	}
	out.apps = []string{}
	for name := range names {
		if canRead(name) && rt.canReadDeploymentApp(r.Context(), canRead, name) {
			out.apps = append(out.apps, name)
		}
	}
	slices.Sort(out.apps)
	return out, nil
}

// incidentChangeCollector gathers both phases of every source under the same row cap.
type incidentChangeCollector struct {
	out     incidentChangeTimeline
	maxRows int
}

func (c *incidentChangeCollector) add(source, phase string, rows []incidentChangeEntry) {
	if len(rows) > c.maxRows {
		rows = rows[:c.maxRows]
		c.out.Truncated = true
		if !slices.Contains(c.out.TruncatedSources, source) {
			c.out.TruncatedSources = append(c.out.TruncatedSources, source)
		}
	}
	for _, e := range rows {
		e.Kind, e.Phase, e.At = source, phase, e.At.UTC()
		e.Summary, e.Actor = secretmask.Mask(e.Summary), secretmask.Mask(e.Actor)
		c.out.Entries = append(c.out.Entries, e)
	}
}

// handleIncidentChangeTimeline lists what changed around an incident, filtered to what the caller may read.
func (rt *Router) handleIncidentChangeTimeline(w http.ResponseWriter, r *http.Request) {
	if !rt.incidentsReady(w) {
		return
	}
	src, ok := rt.incidents.(incidentChangeStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "the incident timeline is not available on this control plane")
		return
	}
	inc, ok := rt.loadIncident(w, r)
	if !ok {
		return
	}
	sight, err := rt.incidentSight(r)
	if err != nil {
		rt.internalError(w, "api: incident timeline: visibility", err)
		return
	}
	padding, maxRows := rt.RuntimeSettings().IncidentTimelineLimits(r.Context())
	impact := inc.StartsAt.UTC()
	until := time.Now().UTC()
	if inc.InternalResolvedAt != nil {
		until = inc.InternalResolvedAt.UTC()
	}
	if until.Before(impact) {
		until = impact
	}
	c := &incidentChangeCollector{maxRows: maxRows, out: incidentChangeTimeline{
		IncidentID: inc.ID, Label: incidentChangeLabel, Note: incidentChangeNote,
		Since: impact.Add(-padding), ImpactAt: impact, Until: until,
		Entries: []incidentChangeEntry{}, TruncatedSources: []string{},
		AuditIncluded: sight.audit, AlertsIncluded: rt.alertNoise != nil,
	}}
	for _, p := range []struct {
		phase        string
		since, until time.Time
	}{{phaseBeforeImpact, c.out.Since, impact}, {phaseDuringIncident, impact, until}} {
		window := store.IncidentWindow{Since: p.since, Until: p.until, Apps: sight.apps, Limit: maxRows + 1}
		if err := rt.collectIncidentChanges(r.Context(), src, sight, window, p.phase, c); err != nil {
			rt.internalError(w, "api: incident timeline failed", err)
			return
		}
	}
	sort.SliceStable(c.out.Entries, func(i, j int) bool { return c.out.Entries[i].At.Before(c.out.Entries[j].At) })
	writeJSON(w, http.StatusOK, c.out)
}

func (rt *Router) collectIncidentChanges(ctx context.Context, src incidentChangeStore, sight incidentSight, window store.IncidentWindow, phase string, c *incidentChangeCollector) error {
	deploys, err := src.ListIncidentDeploys(ctx, window)
	if err != nil {
		return err
	}
	rows := make([]incidentChangeEntry, 0, len(deploys))
	for _, d := range deploys {
		summary := "deploy from " + d.Source
		if d.Branch != "" {
			summary += " branch " + d.Branch
		}
		if sha := d.CommitSHA; sha != "" {
			summary += " commit " + sha[:min(len(sha), shortCommitLen)]
		}
		rows = append(rows, incidentChangeEntry{At: d.At, App: d.App, Status: d.Status, Summary: summary, Ref: d.ID})
	}
	c.add(changeKindDeploy, phase, rows)

	restarts, err := src.ListIncidentRestarts(ctx, window)
	if err != nil {
		return err
	}
	rows = rows[:0:0]
	for _, e := range restarts {
		summary := e.Title
		if summary == "" {
			summary = "app restarted"
		}
		rows = append(rows, incidentChangeEntry{At: e.CreatedAt, App: e.AppName, Actor: e.Actor, Summary: summary, Ref: e.ID})
	}
	c.add(changeKindRestart, phase, rows)

	if rt.alertNoise != nil && window.Until.After(window.Since) {
		f := alerting.HistoryFilter{Apps: sight.apps, Since: window.Since, Before: &window.Until, Limit: window.Limit}
		history, err := rt.alertNoise.ListHistory(ctx, f)
		if err != nil {
			return fmt.Errorf("list alert history: %w", err)
		}
		rows = rows[:0:0]
		for _, h := range history {
			if h.App == "" && !sight.platformAlerts {
				continue
			}
			// Detail and delivery errors stay on the alert history route.
			summary := strings.TrimSpace("alert " + h.RuleName + " " + h.Event)
			rows = append(rows, incidentChangeEntry{At: h.At, App: h.App, Status: h.Severity, Summary: summary, Ref: h.ID})
		}
		c.add(changeKindAlert, phase, rows)
	}

	if !sight.audit {
		return nil
	}
	audit, err := src.ListIncidentAuditChanges(ctx, window)
	if err != nil {
		return err
	}
	rows = rows[:0:0]
	for _, a := range audit {
		at, err := time.Parse(time.RFC3339Nano, a.CreatedAt)
		if err != nil {
			return fmt.Errorf("parse audit time: %w", err)
		}
		summary := a.Method + " " + a.Path
		if a.Action != "" {
			summary = a.Action + " (" + summary + ")"
		}
		rows = append(rows, incidentChangeEntry{At: at, Actor: a.ActorName, Status: fmt.Sprint(a.StatusCode), Summary: summary, Ref: a.ID})
	}
	c.add(changeKindAudit, phase, rows)
	return nil
}
