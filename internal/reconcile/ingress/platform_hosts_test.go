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
