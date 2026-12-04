package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// startCPUTelemetry samples this host's CPU and keeps the CPU readings agents report.
func (s *bootState) startCPUTelemetry(localNodeResource string, db *telemetry.DB, interval time.Duration) {
	// ref: 1ace25d4d344
	ctx, logger := s.ctx, s.logger
	collector := telemetry.NewHostCPUCollector(localNodeResource, db, interval, logger)
	go func() {
		if err := collector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry host cpu collector stopped", slog.String("error", err.Error()))
		}
	}()
	if s.hostReports == nil {
		return
	}
	s.hostReports.OnReport(func(nodeID string, at time.Time, r agent.HostReport) {
		samples := telemetry.HostCPUSamples("node:"+nodeID, at, telemetry.HostCPU{BusyPercent: r.CPUBusyPercent, StealPercent: r.CPUStealPercent}, int(r.CPUCores))
		if len(samples) == 0 {
			return
		}
		if err := db.WriteSamples(ctx, samples); err != nil {
			logger.Warn("telemetry: write agent cpu samples failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
		}
	})
}

// cpuAlertPolicy reads the CPU alert settings on every call, so a change applies without a restart.
func cpuAlertPolicy(settings func() *runtimesettings.Service) func() alerting.CPUAlertPolicy {
	return func() alerting.CPUAlertPolicy {
		c, rs := context.Background(), settings()
		pct := func(k string) float64 { return float64(rs.Int(c, k)) }
		mins := func(k string) time.Duration { return time.Duration(rs.Int(c, k)) * time.Minute }
		return alerting.CPUAlertPolicy{
			HostPercent: pct(runtimesettings.KeyCPUAlertHostPercent), HostWindow: mins(runtimesettings.KeyCPUAlertHostMinutes),
			StealPercent: pct(runtimesettings.KeyCPUAlertStealPercent), StealWindow: mins(runtimesettings.KeyCPUAlertStealMinutes),
			ContainerPercent: pct(runtimesettings.KeyCPUAlertContainerPercent), ContainerWindow: mins(runtimesettings.KeyCPUAlertContainerMinutes),
			PlatformPercent: pct(runtimesettings.KeyCPUAlertPlatformPercent), PlatformWindow: mins(runtimesettings.KeyCPUAlertPlatformMinutes),
			HysteresisPercent: pct(runtimesettings.KeyCPUAlertHysteresis), Cooldown: mins(runtimesettings.KeyCPUAlertCooldownMinutes),
		}
	}
}
