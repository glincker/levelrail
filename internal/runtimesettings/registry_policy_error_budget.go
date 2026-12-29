package runtimesettings

// KeyPolicyErrorBudgetMinPercent is the default floor for the require_error_budget deploy rule.
const KeyPolicyErrorBudgetMinPercent = "policy.error_budget_min_percent"

func init() {
	// ref: 57222e6e916e
	Register(Definition{
		Key: KeyPolicyErrorBudgetMinPercent, Category: CategorySecurity, Kind: KindInt, Default: "0",
		Env: "APP_POLICY_ERROR_BUDGET_MIN_PERCENT", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 100),
		Title:       "Deploy policy error budget floor (percent)",
		Description: "Lowest percent of an app's error budget that must be left when the require_error_budget deploy rule is on. A rule limit overrides it.",
	})
}
