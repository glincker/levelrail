package alerting

import (
	"reflect"
	"testing"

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
