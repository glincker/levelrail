package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startAlertIncidents enables the incident routes and syncs critical alerts into them, off until opted in.
func (s *bootState) startAlertIncidents() {
	cfg, err := incident.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		s.logger.Error("incidents configuration invalid", slog.String("error", err.Error()))
		os.Exit(1)
	}
	if s.alertingDB == nil {
		return
	}
	router := s.apiRouter
	router.SetIncidents(s.db, cfg.UpdateBodyMax)
	guard := incidentAlertGuard{Src: s.alertingDB, Logger: s.logger}
	sync := &incident.AlertSync{Config: cfg, Store: s.db, Rules: s.alertingDB.ListRules, Logger: s.logger,
		SkipMonitorDown: cfg.Enabled,
		Policy: func(ctx context.Context) incident.AlertPolicy {
			rs := router.RuntimeSettings()
			if rs == nil {
				return incident.AlertPolicy{}
			}
			return incident.AlertPolicy{Enabled: rs.Bool(ctx, runtimesettings.KeyAlertIncidentsEnabled),
				PerHour: rs.Int(ctx, runtimesettings.KeyAlertIncidentsPerHour)}
		},
		Muted: func(ctx context.Context, r alerting.Rule, now time.Time) bool {
			return guard.mutedRule(ctx, r, now)
		},
	}
	go sync.Run(s.ctx)
}
