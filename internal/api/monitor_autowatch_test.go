package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAutoWatchJudge(t *testing.T) {
	days := 30
	ok := domainResource{Domain: "a.example.com", ReachableURL: "https://a.example.com", TLSOwner: "acme", TLSDaysLeft: &days}
	cases := []struct {
		name string
		edit func(*domainResource)
		want autoWatchVerdict
	}{
		{"ready", func(*domainResource) {}, autoWatchCreate},
		{"preview", func(d *domainResource) { d.Preview = true }, autoWatchNever},
		{"wildcard", func(d *domainResource) { d.Domain = "*.example.com" }, autoWatchNever},
		{"non-public", func(d *domainResource) { d.TLSOwner = "internal" }, autoWatchNever},
		{"password", func(d *domainResource) { d.HasBasicAuth = true }, autoWatchNever},
		{"maintenance", func(d *domainResource) { d.MaintenanceEnabled = true }, autoWatchLater},
		{"unreachable", func(d *domainResource) { d.ReachableURL = "" }, autoWatchLater},
		{"no certificate yet", func(d *domainResource) { d.TLSDaysLeft = nil }, autoWatchLater},
	}
	for _, c := range cases {
		d := ok
		c.edit(&d)
		if got := autoWatchJudge(d); got != c.want {
			t.Errorf("%s: verdict = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMonitorAutoWatch_OnlyDomainsSeenAfterSwitchOn(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxCount = 1
	svc := monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))})
	rt.SetMonitors(svc)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"old.example.com"}}); err != nil {
		t.Fatal(err)
	}
	var names []string
	list := func(context.Context) ([]domainResource, error) { //nolint:unparam // must match the sweep's list signature
		var out []domainResource
		for _, n := range names {
			out = append(out, domainResource{Domain: n, ReachableURL: "https://" + n, TLSOwner: "proxy"})
		}
		return out, nil
	}
	sweep := func(want int) {
		t.Helper()
		if err := rt.sweepMonitorAutoWatch(ctx, db, list); err != nil {
			t.Fatal(err)
		}
		got, err := svc.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != want {
			t.Fatalf("monitors = %d, want %d", len(got), want)
		}
	}
	names = []string{"old.example.com"}
	sweep(0)
	if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyMonitorsAutoWatch, json.RawMessage(`true`), "test"); err != nil {
		t.Fatal(err)
	}
	sweep(0)
	names = append(names, "new.example.com", "over-limit.example.com")
	sweep(1)
	got, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Name != "new.example.com" {
		t.Fatalf("watched %q", got[0].Name)
	}
	if err := svc.Delete(ctx, got[0].ID); err != nil {
		t.Fatal(err)
	}
	names = names[:2]
	sweep(0)
}

func TestMarkPreviewDomains(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := store.FormatAuditTime(time.Now())
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
		ID: "prv_1", AppName: "web", PRNumber: 1, PreviewAppID: "web-pr-1", Branch: "b", HeadSHA: "abc",
		Status: "active", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	rows := []domainResource{{ServiceName: "web"}, {ServiceName: "web-pr-1"}, {ServiceName: "web-pr-1-api"}, {ServiceName: "web-pr-12"}, {}}
	if err := rt.markPreviewDomains(ctx, rows); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{false, true, true, false, false} {
		if rows[i].Preview != want {
			t.Errorf("%q: preview = %v, want %v", rows[i].ServiceName, rows[i].Preview, want)
		}
	}
}
