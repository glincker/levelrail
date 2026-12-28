package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/incident"
)

// incidentAlertSource is the slice of the alerting store the incident guard reads.
type incidentAlertSource interface {
	ListEnabledRules(ctx context.Context) ([]alerting.Rule, error)
	ListActiveSilences(ctx context.Context, now time.Time) ([]alerting.Silence, error)
	ListMaintenanceWindows(ctx context.Context) ([]alerting.MaintenanceWindow, error)
}

// incidentAlertGuard applies the monitor_down rule switch and the silence and maintenance mutes.
type incidentAlertGuard struct {
	Src    incidentAlertSource
	Logger *slog.Logger
	// Hold quiets monitors whose target is in maintenance; nil holds none.
	Hold *monitorMaintenance
}

func (g incidentAlertGuard) rule(ctx context.Context) (alerting.Rule, bool) {
	rules, err := g.Src.ListEnabledRules(ctx)
	if err != nil {
		g.log().Error("incident guard: list rules failed", slog.String("error", err.Error()))
		return alerting.Rule{}, false
	}
	for _, r := range rules {
		if r.Kind == alerting.KindMonitorDown {
			return r, true
		}
	}
	return alerting.Rule{}, false
}

func (g incidentAlertGuard) log() *slog.Logger {
	if g.Logger != nil {
		return g.Logger
	}
	return slog.Default()
}

// incidentRules maps alert rules for the sync, dropping monitor_down when the monitor opener covers it.
func (g incidentAlertGuard) incidentRules(skipMonitorDown bool) func(context.Context) ([]incident.AlertRule, error) {
	return func(ctx context.Context) ([]incident.AlertRule, error) {
		rules, err := g.Src.ListEnabledRules(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]incident.AlertRule, 0, len(rules))
		for _, r := range rules {
			if skipMonitorDown && r.Kind == alerting.KindMonitorDown {
				continue
			}
			out = append(out, incident.AlertRule{ID: r.ID, Name: r.Name, ResourceID: r.ResourceID, App: r.App(),
				Critical: r.Severity == alerting.SeverityCritical, Firing: r.Firing, FiringSince: r.FiringSince})
		}
		return out, nil
	}
}

// mutedRule reports whether a silence or maintenance window covers a firing alert rule.
// A failed read counts as muted, so an unknown mute never opens an incident; the next sweep retries.
func (g incidentAlertGuard) mutedRule(ctx context.Context, ruleID string, now time.Time) bool {
	rules, err := g.Src.ListEnabledRules(ctx)
	if err != nil {
		g.log().Error("incident guard: list rules failed", slog.String("error", err.Error()))
		return true
	}
	ac := alerting.AlertContext{RuleID: ruleID}
	for _, r := range rules {
		if r.ID == ruleID {
			ac = alerting.AlertContext{RuleID: r.ID, Kind: string(r.Kind), Metric: r.Metric, Labels: r.Labels, Severity: r.Severity, App: r.App(),
				WholeServer: alerting.WatchesWholeServer(r)}
		}
	}
	silences, err := g.Src.ListActiveSilences(ctx, now)
	if err != nil {
		g.log().Error("incident guard: list silences failed", slog.String("error", err.Error()))
		return true
	}
	windows, err := g.Src.ListMaintenanceWindows(ctx)
	if err != nil {
		g.log().Error("incident guard: list maintenance windows failed", slog.String("error", err.Error()))
		return true
	}
	_, ok := alerting.FindMute(silences, windows, ac, now)
	return ok
}

// RuleEnabled reports whether an enabled monitor_down rule exists.
func (g incidentAlertGuard) RuleEnabled(ctx context.Context) bool {
	_, ok := g.rule(ctx)
	return ok
}

// Muted builds the context the monitor_down rule would use and asks FindMute about it.
func (g incidentAlertGuard) Muted(ctx context.Context, monitorID, name string, now time.Time) (string, bool) {
	if reason, held := g.Hold.Held(ctx, monitorID, now); held {
		return reason, true
	}
	r, _ := g.rule(ctx)
	labels := map[string]string{"monitor_id": monitorID, "monitor": name}
	for k, v := range r.Labels {
		labels[k] = v
	}
	ac := alerting.AlertContext{RuleID: r.ID, Kind: string(alerting.KindMonitorDown), Labels: labels, Severity: r.Severity}
	silences, err := g.Src.ListActiveSilences(ctx, now)
	if err != nil {
		g.log().Error("incident guard: list silences failed", slog.String("error", err.Error()))
	}
	windows, err := g.Src.ListMaintenanceWindows(ctx)
	if err != nil {
		g.log().Error("incident guard: list maintenance windows failed", slog.String("error", err.Error()))
	}
	hit, ok := alerting.FindMute(silences, windows, ac, now)
	return hit.Detail, ok
}
