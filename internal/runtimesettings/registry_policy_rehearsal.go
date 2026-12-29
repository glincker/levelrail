package runtimesettings

// KeyPolicyRehearsalWindowHours is the default window for the require_rehearsal deploy rule.
const KeyPolicyRehearsalWindowHours = "policy.rehearsal_window_hours"

func init() {
	// ref: 676672397238
	Register(Definition{
		Key: KeyPolicyRehearsalWindowHours, Category: CategorySecurity, Kind: KindInt, Default: "168",
		Env: "APP_POLICY_REHEARSAL_WINDOW_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 8760),
		Title:       "Deploy policy rehearsal window (hours)",
		Description: "How recent a passed restore rehearsal of an app's database must be when the require_rehearsal deploy rule is on. A rule limit overrides it.",
	})
}
