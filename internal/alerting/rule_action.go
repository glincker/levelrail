package alerting

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Rule action kinds. Each maps to an existing app lifecycle or janitor call, never a shell.
const (
	ActionRestartApp  = "restart_app"
	ActionRedeployApp = "redeploy_app"
	ActionRunCleanup  = "run_cleanup"
)

// ValidAction reports whether a is empty (no action) or a known kind.
func ValidAction(a string) bool {
	// ref: 0be173bfb0fa
	switch a {
	case "", ActionRestartApp, ActionRedeployApp, ActionRunCleanup:
		return true
	}
	return false
}

// ActionNeedsApp is true for kinds that act on the rule's app.
func ActionNeedsApp(a string) bool { return a == ActionRestartApp || a == ActionRedeployApp }

// ActionRunner performs one action and returns a short outcome for the audit row.
// A refusal (protected app, freeze) is an outcome, not an error.
type ActionRunner interface {
	RunRuleAction(ctx context.Context, action, resourceID, ruleID string) (outcome string, err error)
}

// ruleActions gates the runner behind a live switch and a per-rule cooldown.
type ruleActions struct {
	run      ActionRunner
	enabled  func(context.Context) bool
	cooldown func(context.Context) time.Duration
	mu       sync.Mutex
	last     map[string]time.Time
}

// SetRuleActions turns on rule actions. Both gates are runtime settings read per firing.
func (e *Engine) SetRuleActions(run ActionRunner, enabled func(context.Context) bool, cooldown func(context.Context) time.Duration) {
	// ref: 6d2f90b17e45
	e.actions = &ruleActions{run: run, enabled: enabled, cooldown: cooldown, last: map[string]time.Time{}}
}

// runRuleAction runs the rule's action when it starts firing, at most once per cooldown.
func (e *Engine) runRuleAction(ctx context.Context, r Rule) {
	a := e.actions
	if a == nil || r.Action == "" || !a.enabled(ctx) {
		return
	}
	now := e.now()
	a.mu.Lock()
	if prev, ok := a.last[r.ID]; ok && now.Sub(prev) < a.cooldown(ctx) {
		a.mu.Unlock()
		return
	}
	a.last[r.ID] = now
	a.mu.Unlock()
	outcome, err := a.run.RunRuleAction(ctx, r.Action, r.ResourceID, r.ID)
	if err != nil {
		e.logger.Error("alerting: rule action failed", slog.String("rule_id", r.ID), slog.String("action", r.Action), slog.String("error", err.Error()))
		return
	}
	e.logger.Info("alerting: rule action ran", slog.String("rule_id", r.ID), slog.String("action", r.Action), slog.String("outcome", outcome))
}
