package main

import (
	"context"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// restartHistory applies the live retention setting to each recorded restart.
type restartHistory struct {
	db   *store.DB
	keep func(context.Context) int
}

func newRestartHistory(db *store.DB, settings func() *runtimesettings.Service) restartHistory {
	// ref: 66a61fdb7e7b
	return restartHistory{db: db, keep: func(ctx context.Context) int {
		return settings().Int(ctx, runtimesettings.KeyRestartHistoryKeep)
	}}
}

func (h restartHistory) RecordRestartEvent(ctx context.Context, e store.RestartEvent) error {
	return h.db.AddRestartEvent(ctx, e, h.keep(ctx))
}
