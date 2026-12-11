package runtimesettings

// KeyPolicyBackupWindowHours is the default window for the require_recent_backup deploy rule.
const KeyPolicyBackupWindowHours = "policy.backup_window_hours"

func init() {
	// ref: 04372dc2891a
	Register(Definition{
		Key: KeyPolicyBackupWindowHours, Category: CategorySecurity, Kind: KindInt, Default: "24",
		Env: "APP_POLICY_BACKUP_WINDOW_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 8760),
		Title:       "Deploy policy backup window (hours)",
		Description: "How recent a successful backup of an app's volumes and attached database must be when the require_recent_backup deploy rule is on. A rule limit overrides it.",
	})
}
