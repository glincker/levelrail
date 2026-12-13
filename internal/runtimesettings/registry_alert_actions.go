package runtimesettings

// Alert rule action keys: off by default so no rule changes anything unasked.
const (
	KeyAlertsRuleActions        = "alerts.rule_actions"
	KeyAlertsRuleActionCooldown = "alerts.rule_action_cooldown_minutes"
)

func init() {
	// ref: 00ff2e357eaf
	Register(Definition{
		Key: KeyAlertsRuleActions, Category: CategoryObservability, Kind: KindBool, Default: "false",
		Env: "APP_ALERTS_RULE_ACTIONS", Apply: ApplyLive,
		Title:       "Let alert rules run an action",
		Description: "Off by default. When on, a rule with an action (restart_app, redeploy_app or run_cleanup) runs it once when it starts firing, through the same checks as the manual action. Protected apps and deploy freezes are skipped, and every run is audited.",
	})
	Register(Definition{
		Key: KeyAlertsRuleActionCooldown, Category: CategoryObservability, Kind: KindInt, Default: "30",
		Env: "APP_ALERTS_RULE_ACTION_COOLDOWN_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10080),
		Title:       "Minimum minutes between actions of one rule",
		Description: "A rule that fires again inside this window sends its notification but does not run its action again (1 to 10080).",
	})
}
