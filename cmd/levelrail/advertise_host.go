package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/store"
)

// agentCertHosts covers the current address and every replaced one, so agents that still dial
// an old address stay connected, also after a restart.
func agentCertHosts(boot string, db *store.DB) func() []string {
	if db == nil {
		return func() []string { return []string{boot} }
	}
	hosts, err := agentaddr.NewCertHosts(context.Background(), db, agentAdvertiseHost(), boot, time.Now())
	if err != nil {
		slog.Default().Warn("agent address of this start could not be recorded", slog.String("error", err.Error()))
	}
	return hosts.List
}

// advertiseHostFromStore prefers the address saved by the fix-it engine over APP_AGENT_ADVERTISE_HOST.
func advertiseHostFromStore(ctx context.Context, db *store.DB) string {
	if db != nil {
		if v, ok, err := db.GetFixitSetting(ctx, agentaddr.SettingHost); err == nil && ok && v != "" {
			return v
		}
	}
	return agentAdvertiseHost()
}
