package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// agentCertHosts keeps the boot address so connected agents stay valid after the saved one changes.
func agentCertHosts(boot string, db *store.DB) func() []string {
	return func() []string {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if cur := advertiseHostFromStore(ctx, db); cur != boot {
			return []string{boot, cur}
		}
		return []string{boot}
	}
}

// advertiseHostFromStore prefers the address saved by the fix-it engine over APP_AGENT_ADVERTISE_HOST.
func advertiseHostFromStore(ctx context.Context, db *store.DB) string {
	if db != nil {
		if v, ok, err := db.GetFixitSetting(ctx, "agent_advertise_host"); err == nil && ok && v != "" {
			return v
		}
	}
	return agentAdvertiseHost()
}
