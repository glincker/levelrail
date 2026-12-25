package ingress

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

func TestPlatformHostsWinOverServiceClaims(t *testing.T) {
	const host = "platform.example.com"
	tests := []struct {
		name     string
		store    func(*fakeStore)
		opts     []Option
		wantDial string
	}{
		{"dashboard", func(s *fakeStore) { s.settings = store.IngressSettings{PrimaryDomain: host} }, []Option{WithDashboardDial("127.0.0.1:8080")}, "127.0.0.1:8080"},
		{"registry", func(s *fakeStore) { s.registry = store.RegistrySettings{Enabled: true, Host: host} }, []Option{WithRegistryDial("127.0.0.1:5540")}, "127.0.0.1:5540"},
		{"status page", func(s *fakeStore) { s.statusPage = store.StatusPageSettings{Enabled: true, CustomDomain: host} }, []Option{WithDashboardDial("127.0.0.1:8080")}, "127.0.0.1:8080"},
		{"model host", func(*fakeStore) {}, []Option{WithDashboardDial("127.0.0.1:8080"), WithModelHosts(fakeModelHosts{hosts: []string{host}})}, "127.0.0.1:8080"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{host}}
			rt := newFakeRuntime()
			rt.seedRunning(application.ContainerName(app.Name, app.Image, ""), 34567)
			fs := &fakeStore{services: []store.DesiredService{app}}
			tt.store(fs)
			st := &standaloneFakeStore{fakeStore: fs, standalone: []store.StandaloneDomain{{Domain: host, Target: "10.0.0.5:9000"}}}
			applier := &fakeApplier{}
			c := New(st, rt, applier, append([]Option{WithLogger(slog.New(slog.DiscardHandler))}, tt.opts...)...)
			res, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("Reconcile: %v", err)
			}
			got, ok := routeHosts(applier.routes(t))[host]
			if !ok || !strings.Contains(got, `"dial":"`+tt.wantDial+`"`) {
				t.Fatalf("route for %s = %s, want dial %s", host, got, tt.wantDial)
			}
			if !c.issues.has(host, store.DomainConditionDropped) {
				t.Errorf("no dropped condition recorded for the app's claim on %s", host)
			}
			if cond := standaloneCondition(res); cond == nil || !strings.Contains(cond.Message, host) {
				t.Errorf("standalone condition = %+v, want %s unrouted", cond, host)
			}
		})
	}
}

type movedDashboardStore struct {
	*standaloneFakeStore
	previous []string
}

func (s movedDashboardStore) PreviousDashboardHosts(context.Context) ([]string, error) {
	return s.previous, nil
}

func TestPreviousDashboardHostKeepsServing(t *testing.T) {
	const dash = "127.0.0.1:8080"
	fs := &fakeStore{
		settings: store.IngressSettings{PrimaryDomain: "new.example.com"},
		services: []store.DesiredService{{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"taken.example.com"}}},
	}
	st := movedDashboardStore{
		standaloneFakeStore: &standaloneFakeStore{fakeStore: fs, standalone: []store.StandaloneDomain{{Domain: "alone.example.com", Target: "10.0.0.5:9000"}}},
		previous:            []string{"old.example.com", "taken.example.com", "alone.example.com"},
	}
	applier := &fakeApplier{}
	c := New(st, newFakeRuntime(), applier, WithLogger(slog.New(slog.DiscardHandler)), WithDashboardDial(dash))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	hosts := routeHosts(applier.routes(t))
	for host, want := range map[string]bool{"new.example.com": true, "old.example.com": true, "taken.example.com": false, "alone.example.com": false} {
		if got := strings.Contains(hosts[host], `"dial":"`+dash+`"`); got != want {
			t.Errorf("dashboard served on %s = %v, want %v", host, got, want)
		}
	}
}
