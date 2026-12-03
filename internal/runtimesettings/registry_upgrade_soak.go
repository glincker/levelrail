package runtimesettings

// KeyUpgradeSoakSeconds is the post-upgrade soak window.
const KeyUpgradeSoakSeconds = "upgrade.soak_seconds"

func init() {
	Register(Definition{
		Key: KeyUpgradeSoakSeconds, Category: CategoryDeploys, Kind: KindInt, Default: "120",
		Env: "APP_UPGRADE_SOAK_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3600),
		Title:       "Post-upgrade soak window (seconds)",
		Description: "After a self-upgrade first answers healthy, the new release must keep answering health checks for this long before the upgrade counts as settled. A failure inside the window rolls back through the normal automatic restore. 0 turns the soak off.",
	})
}
