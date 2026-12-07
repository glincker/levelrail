package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/profile"
	"github.com/glincker/levelrail/internal/store"
)

// retiredTunnelSwitch is the beta key the Cloudflare tunnel used to sit behind.
const retiredTunnelSwitch = "cloudflare-tunnel"

// settleTunnelUpgrade keeps a tunnel that was parked by the old switch from going public.
func settleTunnelUpgrade(ctx context.Context, db *store.DB, logger *slog.Logger) error {
	// ref: 544d5910f974
	stored, err := db.ListBetaFeatures(ctx)
	if err != nil {
		return fmt.Errorf("settle tunnel upgrade: %w", err)
	}
	inEnv := slices.ContainsFunc(strings.Split(os.Getenv(experimental.EnvVar), ","), func(k string) bool {
		return strings.EqualFold(strings.TrimSpace(k), retiredTunnelSwitch)
	})
	// The suite profile used to switch every feature on unless Settings said otherwise.
	_, chosen := stored[retiredTunnelSwitch]
	wasOn := inEnv || stored[retiredTunnelSwitch] || (!chosen && profile.Active() == profile.Suite)
	parked, err := db.SettleCloudflareTunnelUpgrade(ctx, wasOn)
	if err != nil {
		return fmt.Errorf("settle tunnel upgrade: %w", err)
	}
	if parked {
		logger.Warn("cloudflare tunnel turned off: its beta switch was off before this upgrade; enable it again in Settings to make it public")
	}
	return nil
}
