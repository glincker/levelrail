package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startLANDNS keeps app names on the connected local DNS server; nothing runs until one is connected.
func startLANDNS(ctx context.Context, logger *slog.Logger, router *api.Router) {
	// ref: 34f24108a182
	every := func() time.Duration {
		return router.RuntimeSettings().Duration(ctx, runtimesettings.KeyLANDNSSyncInterval)
	}
	startWhenConfiguredLive(ctx, every, router.LANDNSConnected, func() {
		go func() {
			if err := router.RunLANDNS(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("local dns sync stopped", slog.String("error", err.Error()))
			}
		}()
	})
}
