package runtimesettings

// KeyPolicyProvenRestoreWindowHours is the default window for the require_proven_restore deploy rule.
const KeyPolicyProvenRestoreWindowHours = "policy.proven_restore_window_hours"

func init() {
	// ref: e773f591294f
	Register(Definition{
		Key: KeyPolicyProvenRestoreWindowHours, Category: CategorySecurity, Kind: KindInt, Default: "168",
		Env: "APP_POLICY_PROVEN_RESTORE_WINDOW_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 8760),
		Title:       "Deploy policy proven restore window (hours)",
		Description: "How recent a passed restore drill of an app's volumes and attached database must be when the require_proven_restore deploy rule is on. A rule limit overrides it.",
	})
}
