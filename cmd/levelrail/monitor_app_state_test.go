package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/store"
)

type fakeMonitorApps struct {
	suspended, sleeping        bool
	ownerErr, sleepErr, svcErr error
}

func (f fakeMonitorApps) DomainAppOwnerOf(_ context.Context, domain string) (string, bool, error) {
	return "web", domain == "app.example.com", f.ownerErr
}

func (f fakeMonitorApps) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return &store.DesiredService{Suspended: f.suspended}, f.svcErr
}

func (f fakeMonitorApps) GetAppSleep(context.Context, string) (store.AppSleep, error) {
	return store.AppSleep{Sleeping: f.sleeping}, f.sleepErr
}

func TestMonitorAppStateSkip(t *testing.T) {
	boom := errors.New("boom")
	own := monitor.Monitor{ID: "m", Kind: monitor.KindHTTP, Spec: monitor.Spec{URL: "https://APP.example.com/x"}}
	external := monitor.Monitor{ID: "m", Kind: monitor.KindHTTP, Spec: monitor.Spec{URL: "https://other.example.org"}}
	dns := monitor.Monitor{ID: "m", Kind: monitor.KindDNS, Spec: monitor.Spec{Host: "app.example.com"}}
	tcp := monitor.Monitor{ID: "m", Kind: monitor.KindTCP, Spec: monitor.Spec{Host: "app.example.com", Port: 443}}
	cases := []struct {
		name string
		apps fakeMonitorApps
		m    monitor.Monitor
		want string
	}{
		{"running", fakeMonitorApps{}, own, ""},
		{"stopped", fakeMonitorApps{suspended: true}, own, monitor.StateAppStopped},
		{"stopped tcp", fakeMonitorApps{suspended: true}, tcp, monitor.StateAppStopped},
		{"asleep", fakeMonitorApps{suspended: true, sleeping: true}, own, monitor.StateAppAsleep},
		{"external url", fakeMonitorApps{suspended: true}, external, ""},
		{"dns stays on", fakeMonitorApps{suspended: true}, dns, ""},
		{"owner lookup error", fakeMonitorApps{suspended: true, ownerErr: boom}, own, ""},
		{"sleep lookup error", fakeMonitorApps{suspended: true, sleepErr: boom}, own, ""},
		{"app lookup error", fakeMonitorApps{suspended: true, svcErr: boom}, own, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := monitorAppState{Apps: tc.apps, Logger: slog.Default()}.Skip(context.Background(), tc.m)
			if got != tc.want {
				t.Fatalf("Skip = %q, want %q", got, tc.want)
			}
		})
	}
}
