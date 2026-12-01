package runtimesettings

// KeyAuditVerifyIntervalMinutes is how often the audit hash chain is verified in the background.
const KeyAuditVerifyIntervalMinutes = "audit.verify_interval_minutes"

func init() {
	Register(Definition{
		Key: KeyAuditVerifyIntervalMinutes, Category: CategoryObservability, Kind: KindInt, Default: "1440",
		Env: "APP_AUDIT_VERIFY_INTERVAL_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(0, 43200),
		Title:       "Verify the audit log chain every N minutes",
		Description: "Minutes between background checks of the audit log hash chain. A broken chain raises the audit_chain_broken alert. 0 turns the check off.",
	})
}
