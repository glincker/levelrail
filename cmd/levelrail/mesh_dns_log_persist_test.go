package main

import (
	"context"
	"log/slog"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestMeshDNSQueryLogPersistsAcrossSimulatedRestart(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	env := map[string]string{
		"LEVELRAIL_DNS_QUERY_LOG_RETENTION_HOURS": "24",
		"LEVELRAIL_DNS_QUERY_LOG_ENABLED":         "true",
	}
	settings := runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	newLog := func() *network.QueryLog {
		return network.NewQueryLog(network.QueryLogConfig{
			Enabled: func() bool { return true },
			Size:    func() int { return 10 },
			Privacy: func() string { return network.QueryPrivacyNamesOnly },
		})
	}
	path := filepath.Join(t.TempDir(), "dns-query-log.json")
	src := netip.MustParseAddr("172.18.0.5")

	ctx, stop := context.WithCancel(context.Background())
	first := newLog()
	persistMeshDNSQueryLog(ctx, first, settings, path, slog.Default())
	first.Observe(src, "keep.example.com.", "A", "NOERROR", network.ReasonForwarded, 1, time.Millisecond, time.Now().Add(-time.Hour))
	stop()
	// The goroutine saves on cancel; wait until the file shows up.
	deadline := time.Now().Add(3 * time.Second)
	second := newLog()
	for time.Now().Before(deadline) {
		persistMeshDNSQueryLog(context.Background(), second, settings, path, slog.Default())
		if len(second.Query(network.QueryFilter{})) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := second.Query(network.QueryFilter{})
	if len(got) != 1 || got[0].QName != "keep.example.com." {
		t.Fatalf("restored %+v", got)
	}
}
