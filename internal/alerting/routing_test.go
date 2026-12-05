package alerting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPlanRoutes(t *testing.T) {
	ch := map[string]NotificationChannel{
		"a": {ID: "a", Enabled: true}, "b": {ID: "b", Enabled: true},
		"off": {ID: "off"}, "p1": {ID: "p1", Enabled: true, ProjectID: "p1"},
		"def": {ID: "def", Enabled: true},
	}
	rt := func(id, channel string, mod func(*store.AlertRoute)) store.AlertRoute {
		r := store.AlertRoute{ID: id, ChannelID: channel, Enabled: true}
		if mod != nil {
			mod(&r)
		}
		return r
	}
	def := rt("d", "def", func(r *store.AlertRoute) { r.Default = true })
	web := RouteSubject{App: "web", ProjectID: "p2", TeamID: "t1", Severity: "critical", Kind: "crashloop"}
	tests := []struct {
		name   string
		routes []store.AlertRoute
		s      RouteSubject
		own    string
		want   []string
	}{
		{"first match wins", []store.AlertRoute{rt("1", "a", nil), rt("2", "b", nil), def}, web, "", []string{"a"}},
		{"continue", []store.AlertRoute{rt("1", "a", func(r *store.AlertRoute) { r.Continue = true }), rt("2", "b", nil)}, web, "", []string{"a", "b"}},
		{"matchers all must hold", []store.AlertRoute{rt("1", "a", func(r *store.AlertRoute) { r.App, r.Severity = "web", "info" }), def}, web, "", []string{"def"}},
		{"team and kind", []store.AlertRoute{rt("1", "a", func(r *store.AlertRoute) { r.TeamID, r.Kind = "t1", "crashloop" }), def}, web, "", []string{"a"}},
		{"disabled channel falls back", []store.AlertRoute{rt("1", "off", nil), def}, web, "", []string{"def"}},
		{"other project channel refused", []store.AlertRoute{rt("1", "p1", nil), def}, web, "", []string{"def"}},
		{"project channel refused for platform alert", []store.AlertRoute{rt("1", "p1", nil)}, RouteSubject{Kind: "node_offline"}, "", nil},
		{"own channel suppresses default", []store.AlertRoute{def}, web, "a", nil},
		{"own channel not sent twice", []store.AlertRoute{rt("1", "a", nil), def}, web, "a", nil},
		{"app route ignores platform alert", []store.AlertRoute{rt("1", "a", func(r *store.AlertRoute) { r.App = "web" }), def}, RouteSubject{Kind: "node_offline"}, "", []string{"def"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, d := range PlanRoutes(tt.routes, ch, tt.s, tt.own, tt.own != "").Deliver {
				got = append(got, d.Channel.ID)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

type fakeRoutes struct{ routes []store.AlertRoute }

func (f fakeRoutes) ListAlertRoutes(context.Context) ([]store.AlertRoute, error) {
	return f.routes, nil
}
func (f fakeRoutes) OwnerOfApp(context.Context, string) (*store.ResourceOwner, error) {
	return &store.ResourceOwner{TeamID: "t1", ProjectID: "p2"}, nil
}
func (f fakeRoutes) ListNotificationChannels(context.Context) ([]NotificationChannel, error) {
	return []NotificationChannel{{ID: "a", Enabled: true, Kind: NotifySlack}, {ID: "def", Enabled: true, Kind: NotifySlack}}, nil
}

type captureNotifier struct{ got *[]string }

func (c captureNotifier) Notify(_ context.Context, ev Event) error {
	*c.got = append(*c.got, ev.Rule.ChannelID)
	return nil
}

func TestSendEventRouting(t *testing.T) {
	src := fakeRoutes{routes: []store.AlertRoute{
		{ID: "1", ChannelID: "a", Enabled: true, Severity: SeverityCritical},
		{ID: "d", ChannelID: "def", Enabled: true, Default: true},
	}}
	rule := func(sev, channel string) Rule {
		return Rule{ID: "default-x", ResourceID: "service:web", Severity: sev, ChannelID: channel}
	}
	tests := []struct {
		name string
		ev   Event
		want []string
	}{
		{"seeded rule without destination is routed", Event{Rule: rule(SeverityCritical, "")}, []string{"a"}},
		{"default catches the rest", Event{Rule: rule(SeverityInfo, "")}, []string{"def"}},
		{"own channel kept and route added", Event{Rule: rule(SeverityCritical, "own")}, []string{"own", "a"}},
		{"own browser push is not replaced by the default route", Event{Rule: Rule{ID: "rul_p", ResourceID: "service:web", Severity: SeverityInfo, NotifyKind: NotifyWebpush}}, []string{""}},
		{"own browser push kept and route added", Event{Rule: Rule{ID: "default-p", ResourceID: "service:web", Severity: SeverityCritical, NotifyKind: NotifyWebpush}}, []string{"", "a"}},
		{"escalation is not routed", Event{Rule: rule(SeverityCritical, "own"), skipRoutes: true}, []string{"own"}},
		{"grouped rules are each matched", Event{Rule: rule(SeverityInfo, "own"), grouped: []Rule{rule(SeverityInfo, "own"), rule(SeverityCritical, "own")}}, []string{"own", "a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			e := &Engine{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), newNotifier: func(Rule) Notifier { return captureNotifier{&got} }}
			e.rules = noDeliveryStore{}
			e.SetAlertRouting(src, src)
			if err := e.sendEvent(context.Background(), tt.ev); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

type failingChannel struct{ id string }

func (f failingChannel) Notify(_ context.Context, ev Event) error {
	if ev.Rule.ChannelID == f.id {
		return errors.New("boom")
	}
	return nil
}

func TestSendEventRouteFailuresStayPerChannel(t *testing.T) {
	src := fakeRoutes{routes: []store.AlertRoute{{ID: "1", ChannelID: "a", Enabled: true}}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &Engine{logger: logger, rules: noDeliveryStore{}, newNotifier: func(Rule) Notifier { return failingChannel{"a"} }}
	e.SetAlertRouting(src, src)
	for _, channel := range []string{"own", ""} {
		e.noise = NewNoiseControl(NoiseConfig{RateLimit: 1, RateWindow: time.Hour}, nil, nil, logger)
		for _, step := range []string{"routed send fails", "routed channel rate limited"} {
			err := e.sendEvent(context.Background(), Event{Rule: Rule{ID: "default-x", ResourceID: "service:web", ChannelID: channel}})
			// Only an alert that reached nobody after a real send attempt fails, so it is retried.
			if wantErr := channel == "" && step == "routed send fails"; (err != nil) != wantErr {
				t.Fatalf("%s, own channel %q: %v", step, channel, err)
			}
		}
	}
	e.newNotifier = func(Rule) Notifier { return failingChannel{"own"} }
	if err := e.sendEvent(context.Background(), Event{Rule: Rule{ID: "r", ResourceID: "service:web", ChannelID: "own"}}); err == nil {
		t.Fatal("own delivery failure must still be reported")
	}
}

type brokenOwners struct{ fakeRoutes }

func (brokenOwners) OwnerOfApp(context.Context, string) (*store.ResourceOwner, error) {
	return nil, errors.New("lookup failed")
}

func TestSendEventOwnerLookupFailureSkipsRoutes(t *testing.T) {
	src := brokenOwners{fakeRoutes{routes: []store.AlertRoute{{ID: "1", ChannelID: "a", Enabled: true}, {ID: "d", ChannelID: "def", Enabled: true, Default: true}}}}
	var got []string
	e := &Engine{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), rules: noDeliveryStore{}, newNotifier: func(Rule) Notifier { return captureNotifier{&got} }}
	e.SetAlertRouting(src, src)
	if err := e.sendEvent(context.Background(), Event{Rule: Rule{ID: "r", ResourceID: "service:web", ChannelID: "own"}}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"own"}) {
		t.Fatalf("got %v, want only the own channel", got)
	}
}

type noDeliveryStore struct{ RuleStore }

func (noDeliveryStore) RecordNotificationDelivery(context.Context, NotificationDelivery) error {
	return nil
}
