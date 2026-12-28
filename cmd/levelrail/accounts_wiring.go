package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ticker"
)

// serverAccountsOption wires login review and the loop that reverts unconfirmed removals.
func serverAccountsOption(ctx context.Context, db *store.DB, logger *slog.Logger) api.Option {
	// ref: 28a96b98d5b3
	settings := runtimesettings.New(db, os.LookupEnv)
	svc := &hostactions.Accounts{Store: db, Window: func(ctx context.Context) time.Duration {
		return settings.Duration(ctx, runtimesettings.KeyAccountsUndoWindow)
	}}
	go func() {
		err := footprint.Every(ctx, "login removal revert", ticker.Safe(time.Second*30, ticker.DefaultInterval), logger, svc.Tick)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("login removal revert stopped", slog.String("error", err.Error()))
		}
	}()
	return api.WithServerAccounts(svc)
}
