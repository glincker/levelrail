package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

type fakeMonitorHosts struct {
	maintained []store.DomainMaintenance
	err        error
}

func (f fakeMonitorHosts) ListActiveDomainMaintenance(context.Context, time.Time) ([]store.DomainMaintenance, error) {
	return f.maintained, f.err
}

func (fakeMonitorHosts) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return []store.DesiredService{
		{Name: "web", Domains: []string{"web.example.com"}},
		{Name: "api", Domains: []string{"api.example.com"}},
	}, nil
}

func (fakeMonitorHosts) ListAllServiceEnvironmentDomains(context.Context) (map[string]map[string][]string, error) {
	return nil, nil
}

type staticDowns []alerting.MonitorDown

func (s staticDowns) MonitorsDown() []alerting.MonitorDown {
	return append([]alerting.MonitorDown(nil), s...)
}

func holdFor(hosts fakeMonitorHosts, alerts incidentAlertSource) *monitorMaintenance {
	return &monitorMaintenance{Hosts: hosts, Alerts: alerts, Logger: slog.New(slog.DiscardHandler),
		Monitor: func(_ context.Context, id string) (monitor.Monitor, error) {
			return monitor.Monitor{ID: id, Kind: monitor.KindHTTP, Spec: monitor.Spec{URL: "https://" + id + ".example.com/x"}}, nil
		}}
}

func TestHeldMonitorDowns(t *testing.T) {
	downs := staticDowns{{MonitorID: "web"}, {MonitorID: "api"}}
	for name, c := range map[string]struct {
		hosts  fakeMonitorHosts
		alerts incidentAlertSource
		want   []string
	}{
		"nothing planned":    {fakeMonitorHosts{}, failingAlertSource{}, []string{"web", "api"}},
		"domain maintenance": {fakeMonitorHosts{maintained: []store.DomainMaintenance{{Domain: "web.example.com"}}}, failingAlertSource{}, []string{"api"}},
		"muted app":          {fakeMonitorHosts{}, mutedWebSource{}, []string{"api"}},
		"failed read":        {fakeMonitorHosts{err: errors.New("boom")}, failingAlertSource{silences: errors.New("boom")}, []string{"web", "api"}},
	} {
		got := heldMonitorDowns{ctx: context.Background(), src: downs, hold: holdFor(c.hosts, c.alerts)}.MonitorsDown()
		if len(got) != len(c.want) {
			t.Errorf("%s: downs = %v, want %v", name, got, c.want)
			continue
		}
		for i := range got {
			if got[i].MonitorID != c.want[i] {
				t.Errorf("%s: downs = %v, want %v", name, got, c.want)
			}
		}
	}
}

func TestIncidentGuardMutesHeldMonitor(t *testing.T) {
	hold := holdFor(fakeMonitorHosts{maintained: []store.DomainMaintenance{{Domain: "web.example.com"}}}, failingAlertSource{})
	g := incidentAlertGuard{Src: failingAlertSource{}, Logger: slog.New(slog.DiscardHandler), Hold: hold}
	for id, want := range map[string]bool{"web": true, "api": false} {
		if _, got := g.Muted(context.Background(), id, id, time.Now()); got != want {
			t.Errorf("%s: muted = %v, want %v", id, got, want)
		}
	}
}
