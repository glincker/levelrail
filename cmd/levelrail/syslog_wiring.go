package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/syslogin"
	"github.com/glincker/levelrail/internal/telemetry"
)

// syslogOption starts the LAN syslog receiver; it listens only once syslog.enabled is on.
func syslogOption(ctx context.Context, db *store.DB, logs *telemetry.DB, logger *slog.Logger) api.Option {
	// ref: e218902c83b0
	if logs == nil {
		return func(*api.Router) {}
	}
	srv := &syslogin.Server{Config: api.SyslogConfig(runtimesettings.New(db, os.LookupEnv)), Write: logs.WriteLogBatch, Logger: logger}
	go srv.Run(ctx)
	return api.WithSyslogReceiver(srv)
}
