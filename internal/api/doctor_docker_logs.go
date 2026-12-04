package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/hostlogs"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	// Samples must span this share of the window, and this share of them must be over the line.
	dockerdCPUCoverage  = 0.8
	dockerdCPUAgreement = 0.9
)

func hostLogCheck(code, name string, f hostlogs.Finding) doctorCheckResource {
	// ref: 6136cb50dec2
	status := doctorStatusUnknown
	switch f.Status {
	case hostlogs.OK:
		status = doctorStatusOK
	case hostlogs.Warn:
		status = doctorStatusWarn
	case hostlogs.Unknown:
	}
	return doctorCheckResource{Code: code, Name: name, Status: status, Message: f.Message, Fix: f.Fix}
}

func (rt *Router) logReaderMaxAge(ctx context.Context) time.Duration {
	return time.Duration(rt.RuntimeSettings().Limit(ctx, runtimesettings.KeyDockerLogReaderMaxAge)) * time.Minute
}

func (rt *Router) doctorCheckLogrotateConflict(context.Context) doctorCheckResource {
	return hostLogCheck("docker_logrotate_conflict", "Docker log rotation conflict", hostlogs.Probe{}.LogrotateConflict())
}

func (rt *Router) doctorCheckStaleLogReaders(ctx context.Context) doctorCheckResource {
	return hostLogCheck("docker_log_readers", "Long running docker log readers", hostlogs.Probe{}.StaleFollowers(rt.logReaderMaxAge(ctx)))
}

// HostLogHazards feeds the built in alert. known is false when any probe could not look and none found a problem.
func (rt *Router) HostLogHazards(ctx context.Context) (notices []string, known bool) {
	known = true
	for _, f := range []hostlogs.Finding{hostlogs.Probe{}.LogrotateConflict(), hostlogs.Probe{}.StaleFollowers(rt.logReaderMaxAge(ctx))} {
		switch f.Status {
		case hostlogs.Warn:
			notices = append(notices, strings.TrimSuffix(f.Message, ".")+". "+f.Fix)
		case hostlogs.Unknown:
			known = false
		case hostlogs.OK:
		}
	}
	return notices, known || len(notices) > 0
}

func (rt *Router) doctorCheckDockerdCPU(ctx context.Context) doctorCheckResource {
	const code, name = "dockerd_cpu", "Docker daemon CPU"
	unknown := doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "not enough Docker daemon CPU samples yet"}
	if rt.telemetry == nil {
		return unknown
	}
	rs := rt.RuntimeSettings()
	threshold := float64(rs.Int(ctx, runtimesettings.KeyCPUAlertPlatformPercent))
	window := time.Duration(rs.Int(ctx, runtimesettings.KeyCPUAlertPlatformMinutes)) * time.Minute
	now := time.Now()
	samples, err := rt.telemetry.QueryMetrics(ctx, telemetry.PlatformCPUResourceID, telemetry.MetricDockerdCPUPercent, now.Add(-window), now)
	if err != nil {
		return unknown
	}
	busy, ok := sustainedOver(samples, threshold, window, now)
	if !ok {
		return unknown
	}
	if !busy {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: fmt.Sprintf("not above %.0f%% of one core for the last %s", threshold, window)}
	}
	return doctorCheckResource{
		Code: code, Name: name, Status: doctorStatusWarn,
		Message: fmt.Sprintf("dockerd stayed above %.0f%% of one core for %s", threshold, window),
		Fix:     "Look for stuck docker logs clients and logrotate rules over Docker's log files (the two checks beside this one).",
	}
}

// sustainedOver reports whether the samples stayed over threshold; ok is false when they do not cover the window.
func sustainedOver(samples []telemetry.Sample, threshold float64, window time.Duration, now time.Time) (busy, ok bool) {
	if len(samples) < 2 || now.Sub(samples[0].Timestamp) < time.Duration(float64(window)*dockerdCPUCoverage) {
		return false, false
	}
	over := 0
	for _, s := range samples {
		if s.Value >= threshold {
			over++
		}
	}
	return float64(over) >= dockerdCPUAgreement*float64(len(samples)), true
}
