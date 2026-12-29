package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// startAlertIncidents enables the incident routes and syncs critical alerts into them, off until opted in.
func (s *bootState) startAlertIncidents() {
	// ref: 58d3e923f1b8
	if s.alertingDB == nil {
		return
	}
	// A bad value must not stop boot: the config already carries the default for it.
	cfg, err := incident.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		s.logger.Warn("incidents configuration invalid, using defaults", slog.String("error", err.Error()))
	}
	router := s.apiRouter
	incidents := s.incidentStore()
	router.SetIncidents(incidents, cfg.UpdateBodyMax)
	guard := incidentAlertGuard{Src: s.alertingDB, Logger: s.logger}
	sync := &incident.AlertSync{Config: cfg, Store: incidents, Rules: guard.incidentRules(cfg.Enabled), Logger: s.logger,
		Policy: func(ctx context.Context) incident.AlertPolicy {
			rs := router.RuntimeSettings()
			if rs == nil {
				return incident.AlertPolicy{}
			}
			return incident.AlertPolicy{Enabled: rs.Bool(ctx, runtimesettings.KeyAlertIncidentsEnabled),
				PerHour: rs.Int(ctx, runtimesettings.KeyAlertIncidentsPerHour)}
		},
		Muted: guard.mutedRule,
	}
	go sync.Run(s.ctx)
}
