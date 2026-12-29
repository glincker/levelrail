package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// errorBudgetState reads the budget left on each of the app's SLO alert rules. It returns nil when the
// rule is off; anything it cannot read is reported as unknown, so the rule fails closed.
func (rt *Router) errorBudgetState(ctx context.Context, set policy.Set, app string, now time.Time) *policy.BudgetState {
	// ref: 6f1cbba3c4a5
	r, ok := set[policy.RuleRequireErrorBudget]
	if !ok || (r.Mode != policy.ModeWarn && r.Mode != policy.ModeEnforce) {
		return nil
	}
	st := &policy.BudgetState{}
	if rs := rt.RuntimeSettings(); rs != nil {
		st.MinPercent = float64(rs.Int(ctx, runtimesettings.KeyPolicyErrorBudgetMinPercent))
	}
	// Without alert rules there is nowhere to define an SLO.
	if rt.alertRules == nil {
		return st
	}
	rules, err := rt.alertRules.ListRulesForResource(ctx, "service:"+app)
	if err != nil {
		rt.logger.Warn("api: deploy policy: slo rules", slog.String("name", app), slog.Any("error", err))
		st.Unknown = "the app's alert rules could not be read"
		return st
	}
	for _, rule := range rules {
		if rule.Kind != alerting.KindSLOBurn || rule.SLO == nil {
			continue
		}
		if rt.telemetry == nil {
			st.Unknown = "request metrics are not available on this control plane"
			return st
		}
		s, err := alerting.ComputeSLOStatus(ctx, rt.telemetry, app, *rule.SLO, alerting.SLOPolicyFromEnv(), now)
		if err != nil {
			rt.logger.Warn("api: deploy policy: error budget", slog.String("name", app), slog.Any("error", err))
			st.Unknown = "the request metrics of the app could not be read"
			return st
		}
		st.SLOs = append(st.SLOs, policy.BudgetSLO{Name: rule.Name, Remaining: s.BudgetRemaining})
	}
	return st
}
