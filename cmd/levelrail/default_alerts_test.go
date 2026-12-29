package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func TestSeedMonitorAlertsOnRuntimeEnable(t *testing.T) {
	t.Setenv("APP_MONITORS_ENABLED", "false")
	ctx := context.Background()
	db, err := alerting.Open(ctx, filepath.Join(t.TempDir(), "alerts.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	seedMonitorAlerts(ctx, slog.New(slog.DiscardHandler), db)

	rules, err := db.ListDefaultRules(ctx)
	if err != nil {
		t.Fatalf("ListDefaultRules() error = %v", err)
	}
	for _, r := range rules {
		if r.Kind == alerting.KindMonitorDown {
			return
		}
	}
	t.Error("monitor_down default rule was not seeded")
}
