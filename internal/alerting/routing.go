package alerting

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
	// ref: a424d6196489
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

// SubjectForRule describes a rule's alert. Callers must not plan routes when it returns an error.
func SubjectForRule(ctx context.Context, src AlertRouteSource, r Rule) (RouteSubject, error) {
	s := RouteSubject{Severity: severityOrDefault(r.Severity), Kind: string(r.Kind)}
	app, ok := strings.CutPrefix(r.subjectResource(), "service:")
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

var (
	errRouteQuiet       = errors.New("alerting: routed channel is in quiet hours")
	errRouteRateLimited = errors.New("alerting: routed channel rate limit reached")
)

// hasOwnDestination reports whether the rule delivers somewhere itself; browser push needs no channel or URL.
func hasOwnDestination(r Rule) bool {
	return r.ChannelID != "" || r.NotifyURL != "" || r.NotifyKind == NotifyWebpush
}

// routedRules returns one copy of the event's rule per routed channel.
// A grouped event covers several rules of one resource, so each of them is matched.
func (e *Engine) routedRules(ctx context.Context, ev Event) ([]Rule, error) {
	if e.routing == nil || ev.skipRoutes {
		return nil, nil
	}
	r := ev.Rule
	matched := ev.grouped
	if len(matched) == 0 {
		matched = []Rule{r}
	}
	var out []Rule
	var errs []error
	seen := map[string]bool{}
	for _, m := range matched {
		s, err := SubjectForRule(ctx, e.routing.routes, m)
		if err != nil {
			// A partial subject could match unscoped or default routes meant for other alerts.
			errs = append(errs, err)
			continue
		}
		plan, err := BuildRoutePlan(ctx, e.routing.routes, e.routing.channels, s, r.ChannelID, hasOwnDestination(r))
		errs = append(errs, err)
		for _, t := range plan.Deliver {
			if seen[t.Channel.ID] {
				continue
			}
			seen[t.Channel.ID] = true
			c := r
			c.ChannelID, c.NotifyKind, c.NotifyURL = t.Channel.ID, t.Channel.Kind, t.Channel.NotifyURL
			c.Severity = m.Severity
			out = append(out, c)
		}
	}
	return out, errors.Join(errs...)
}

// allowRoute applies the routed channel's quiet hours and rate limit.
func (n *NoiseControl) allowRoute(ctx context.Context, r Rule, resolved bool, now time.Time) error {
	if !resolved && n.quietNow(ctx, r, now) {
		return errRouteQuiet
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.limiter.allow("route:"+r.ChannelID, n.cfg.RateLimit, n.cfg.RateWindow, now) {
		return errRouteRateLimited
	}
	return nil
}
