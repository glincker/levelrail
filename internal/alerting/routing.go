package alerting

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Why a route did or did not deliver.
const (
	RouteSent             = "route"
	RouteFallback         = "default"
	RouteSkipDisabled     = "channel_disabled"
	RouteSkipMissing      = "channel_missing"
	RouteSkipOtherProject = "channel_other_project"
	RouteSkipDuplicate    = "duplicate_channel"
)

// RouteSubject is the alert being routed. App is empty for node, domain and platform alerts.
type RouteSubject struct {
	App       string
	ProjectID string
	TeamID    string
	Severity  string
	Kind      string
}

// RouteTarget is one route outcome for a subject.
type RouteTarget struct {
	Route   store.AlertRoute
	Channel NotificationChannel
	Reason  string
}

// RoutePlan is who receives an alert beyond the rule's own destination.
type RoutePlan struct {
	Deliver []RouteTarget
	Skipped []RouteTarget
}

// RouteMatches reports whether every non-empty matcher of r equals the subject.
func RouteMatches(r store.AlertRoute, s RouteSubject) bool {
	eq := func(want, got string) bool { return want == "" || want == got }
	return eq(r.App, s.App) && eq(r.ProjectID, s.ProjectID) && eq(r.TeamID, s.TeamID) &&
		eq(r.Severity, severityOrDefault(s.Severity)) && eq(r.Kind, s.Kind)
}

// ChannelMayCarry is the same limit direct attachment has: a project channel carries only that project's app alerts.
func ChannelMayCarry(c NotificationChannel, s RouteSubject) bool {
	return c.ProjectID == "" || (s.App != "" && s.ProjectID == c.ProjectID)
}

// PlanRoutes walks routes in the given order; the first match wins unless it continues.
// Default routes apply only when neither the rule's own channel nor a matched route reaches anyone.
func PlanRoutes(routes []store.AlertRoute, channels map[string]NotificationChannel, s RouteSubject, ownChannelID string, hasOwn bool) RoutePlan {
	var p RoutePlan
	used := map[string]bool{}
	if ownChannelID != "" {
		used[ownChannelID] = true
	}
	covered := false
	consider := func(r store.AlertRoute, reason string) {
		c, ok := channels[r.ChannelID]
		t := RouteTarget{Route: r, Channel: c, Reason: reason}
		switch {
		case !ok:
			t.Reason = RouteSkipMissing
		case !c.Enabled:
			t.Reason = RouteSkipDisabled
		case !ChannelMayCarry(c, s):
			t.Reason = RouteSkipOtherProject
		case used[c.ID]:
			t.Reason, covered = RouteSkipDuplicate, true
		default:
			used[c.ID], covered = true, true
			p.Deliver = append(p.Deliver, t)
			return
		}
		p.Skipped = append(p.Skipped, t)
	}
	for _, r := range routes {
		if !r.Enabled || r.Default || !RouteMatches(r, s) {
			continue
		}
		consider(r, RouteSent)
		if !r.Continue {
			break
		}
	}
	if hasOwn || covered {
		return p
	}
	for _, r := range routes {
		if r.Enabled && r.Default {
			consider(r, RouteFallback)
		}
	}
	return p
}

// AlertRouteSource reads routes and app ownership. *store.DB satisfies it.
type AlertRouteSource interface {
	ListAlertRoutes(ctx context.Context) ([]store.AlertRoute, error)
	OwnerOfApp(ctx context.Context, name string) (*store.ResourceOwner, error)
}

// RouteChannelSource reads the channels routes point at. *DB satisfies it.
type RouteChannelSource interface {
	ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error)
}

// SubjectForRule describes a rule's alert. A failed owner lookup leaves project and team empty, which fails closed.
func SubjectForRule(ctx context.Context, src AlertRouteSource, r Rule) (RouteSubject, error) {
	s := RouteSubject{Severity: severityOrDefault(r.Severity), Kind: string(r.Kind)}
	app, ok := strings.CutPrefix(r.ResourceID, "service:")
	if !ok || app == "" || IsPlatformKind(r.Kind) || IsDefaultRule(r) {
		return s, nil
	}
	s.App = app
	o, err := src.OwnerOfApp(ctx, app)
	if err != nil {
		return s, fmt.Errorf("alerting: owner of %q: %w", app, err)
	}
	if o != nil {
		s.ProjectID, s.TeamID = o.ProjectID, o.TeamID
	}
	return s, nil
}

// BuildRoutePlan loads routes and channels and plans one subject.
func BuildRoutePlan(ctx context.Context, src AlertRouteSource, channels RouteChannelSource, s RouteSubject, ownChannelID string, hasOwn bool) (RoutePlan, error) {
	routes, err := src.ListAlertRoutes(ctx)
	if err != nil || len(routes) == 0 {
		return RoutePlan{}, err
	}
	list, err := channels.ListNotificationChannels(ctx)
	if err != nil {
		return RoutePlan{}, err
	}
	byID := make(map[string]NotificationChannel, len(list))
	for _, c := range list {
		byID[c.ID] = c
	}
	return PlanRoutes(routes, byID, s, ownChannelID, hasOwn), nil
}

type alertRouting struct {
	routes   AlertRouteSource
	channels RouteChannelSource
}

// SetAlertRouting enables routing rules on top of each rule's own destination.
func (e *Engine) SetAlertRouting(routes AlertRouteSource, channels RouteChannelSource) {
	e.routing = &alertRouting{routes: routes, channels: channels}
}

// routedRules returns one copy of r per routed channel, honoring that channel's quiet hours.
func (e *Engine) routedRules(ctx context.Context, r Rule, hasOwn bool) ([]Rule, error) {
	if e.routing == nil {
		return nil, nil
	}
	s, ownerErr := SubjectForRule(ctx, e.routing.routes, r)
	plan, err := BuildRoutePlan(ctx, e.routing.routes, e.routing.channels, s, r.ChannelID, hasOwn)
	if err != nil {
		return nil, errors.Join(ownerErr, err)
	}
	out := make([]Rule, 0, len(plan.Deliver))
	for _, t := range plan.Deliver {
		c := r
		c.ChannelID, c.NotifyKind, c.NotifyURL = t.Channel.ID, t.Channel.Kind, t.Channel.NotifyURL
		out = append(out, c)
	}
	return out, ownerErr
}
