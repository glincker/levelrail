package main

import (
	"context"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// appIPMap caches container IP to app name, rebuilt lazily so the DNS hot path never waits on Docker.
type appIPMap struct {
	mu      sync.Mutex
	ips     map[string]string
	built   time.Time
	loading bool
}

// newMeshDNSQueryLog builds the query log whose knobs all come from live runtime settings.
func newMeshDNSQueryLog(settings *runtimesettings.Service, client *docker.Client, logger *slog.Logger) *network.QueryLog {
	m := &appIPMap{ips: map[string]string{}}
	ctx := context.Background()
	return network.NewQueryLog(network.QueryLogConfig{
		Enabled: func() bool { return settings.Bool(ctx, runtimesettings.KeyDNSQueryLogEnabled) },
		Size:    func() int { return settings.Int(ctx, runtimesettings.KeyDNSQueryLogSize) },
		Privacy: func() string { return settings.String(ctx, runtimesettings.KeyDNSQueryLogPrivacy) },
		AppForIP: func(a netip.Addr) string {
			return m.lookup(a, settings.Duration(ctx, runtimesettings.KeyDNSQueryLogAppRefresh), client, logger)
		},
	})
}

func (m *appIPMap) lookup(a netip.Addr, maxAge time.Duration, client *docker.Client, logger *slog.Logger) string {
	m.mu.Lock()
	app := m.ips[a.String()]
	stale := time.Since(m.built) > maxAge && !m.loading
	if stale {
		m.loading = true
	}
	m.mu.Unlock()
	if stale && client != nil {
		go m.refresh(client, logger)
	}
	return app
}

func (m *appIPMap) refresh(client *docker.Client, logger *slog.Logger) {
	ips, err := client.AppContainerIPs(context.Background())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loading = false
	m.built = time.Now()
	if err != nil {
		logger.Warn("mesh dns: app ip map refresh failed", slog.String("error", err.Error()))
		return
	}
	m.ips = ips
}

// persistMeshDNSQueryLog restores the saved log at boot and saves it on an interval while retention is set.
func persistMeshDNSQueryLog(ctx context.Context, qlog *network.QueryLog, settings *runtimesettings.Service, path string, logger *slog.Logger) {
	retention := func() time.Duration {
		return time.Duration(settings.Int(ctx, runtimesettings.KeyDNSQueryLogRetention)) * time.Hour
	}
	if err := qlog.LoadFile(path, retention(), time.Now()); err != nil {
		logger.Warn("mesh dns: restore query log failed", slog.String("error", err.Error()))
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = qlog.SaveFile(path, retention(), time.Now())
				return
			case <-t.C:
				if err := qlog.SaveFile(path, retention(), time.Now()); err != nil {
					logger.Warn("mesh dns: save query log failed", slog.String("error", err.Error()))
				}
			}
		}
	}()
}
