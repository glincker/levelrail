package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// DefaultAlertCooldown applies when no settings reader is wired.
const DefaultAlertCooldown = 10 * time.Minute

const (
	alertContentType     = "application/json; source=alert"
	alertDefaultSeverity = "warning"
)

var alertSeverities = []string{"info", "warning", "critical"}

// FiredAlert is a rule that just started firing. App and ProjectID name the
// app it fires for, empty when there is none.
type FiredAlert struct {
	RuleID   string `json:"rule_id"`
	Rule     string `json:"alert_rule"`
	Severity string `json:"severity"`
	App      string `json:"app,omitempty"`
	// Value is the metric reading and FiredAt the RFC3339 start of the firing, both optional.
	Value     string `json:"value,omitempty"`
	FiredAt   string `json:"fired_at,omitempty"`
	ProjectID string `json:"-"`
	// Platform marks a platform, default or node rule. Only these start instance
	// pipelines, since app writers name their own rules freely.
	Platform bool `json:"-"`
}

// AlertOf returns the alert that started r. Only engine started runs count,
// since a webhook caller controls its own payload.
func AlertOf(r store.PipelineRun) (FiredAlert, bool) {
	// ref: ae615383120e
	var a FiredAlert
	if r.TriggerKind != TriggerAlert || json.Unmarshal([]byte(r.TriggerPayload), &a) != nil || a.Rule == "" {
		return FiredAlert{}, false
	}
	return a, true
}

// ownerSeesAlert keeps a trigger from crossing owners.
func ownerSeesAlert(owner string, a FiredAlert) bool {
	scope, projectID := store.ParsePipelineOwner(owner)
	switch scope {
	case store.PipelineScopeInstance:
		return a.Platform
	case store.PipelineScopeProject:
		return a.App != "" && projectID != "" && projectID == a.ProjectID
	}
	return a.App != "" && owner == a.App
}

func (t *AlertTrigger) accepts(a FiredAlert) bool {
	return t != nil && slices.Contains(t.Rules, a.Rule) && (len(t.Severity) == 0 || slices.Contains(t.Severity, a.Severity))
}

// alertCoolingDown reads the last run from the store, so a restart keeps the window.
func (e *Engine) alertCoolingDown(ctx context.Context, pipelineID, ruleID string) (bool, error) {
	wait := DefaultAlertCooldown
	if f := e.cfg.AlertCooldown; f != nil {
		wait = f(ctx)
	}
	last, found, err := e.cfg.Store.LastAlertPipelineRunAt(ctx, pipelineID, ruleID)
	if err != nil {
		return false, err
	}
	return found && e.cfg.Now().Sub(last) < wait, nil
}

// AlertFired starts the enabled pipelines that listen for this rule.
func (e *Engine) AlertFired(ctx context.Context, a FiredAlert) {
	if a.Severity == "" {
		a.Severity = alertDefaultSeverity
	}
	pipes, err := e.cfg.Store.ListPipelines(ctx, "")
	if err != nil {
		e.cfg.Logger.Warn("pipeline: list alert pipelines failed", slog.String("rule_id", a.RuleID), slog.String("error", err.Error()))
		return
	}
	payload, _ := json.Marshal(a)
	ev := Event{Kind: TriggerAlert}
	for _, p := range pipes {
		if !p.Enabled || !ownerSeesAlert(p.AppName, a) {
			continue
		}
		def, issues := Validate([]byte(p.YAML))
		if len(issues) > 0 || !def.On.Alert.accepts(a) {
			continue
		}
		cooling, err := e.alertCoolingDown(ctx, p.ID, a.RuleID)
		if err != nil {
			e.cfg.Logger.Warn("pipeline: read alert cooldown failed", slog.String("pipeline_id", p.ID), slog.String("error", err.Error()))
			continue
		}
		if cooling {
			e.logTrigger(ctx, p.AppName, p.Name, ev, "", "", store.TriggerSkipped,
				fmt.Sprintf("alert %q is within the pipelines.alert_trigger_cooldown setting", a.Rule), "")
			continue
		}
		started, err := e.Start(ctx, p, StartOptions{
			Trigger: TriggerAlert, Actor: "alert:" + a.Rule, Payload: payload, PayloadContentType: alertContentType,
		})
		if err != nil {
			e.logTrigger(ctx, p.AppName, p.Name, ev, "", "", store.TriggerSkipped, err.Error(), "")
			e.cfg.Logger.Warn("pipeline: start alert pipeline failed", slog.String("pipeline_id", p.ID), slog.String("error", err.Error()))
			continue
		}
		e.logTrigger(ctx, p.AppName, p.Name, ev, "", "", store.TriggerStarted, fmt.Sprintf("alert %q", a.Rule), started.ID)
	}
}
