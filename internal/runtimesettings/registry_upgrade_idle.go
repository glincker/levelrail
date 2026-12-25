package runtimesettings

import "time"

// How running work holds back a control plane upgrade.
const (
	KeyUpgradeIdleWaitLimit     = "upgrade.idle_wait_limit"
	KeyUpgradeRunningWorkMaxAge = "upgrade.running_work_max_age"
)

func init() {
	// ref: 3cc395187993
	Register(Definition{
		Key: KeyUpgradeIdleWaitLimit, Category: CategoryDeploys, Kind: KindDuration, Default: "6h", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(10*time.Minute, 7*24*time.Hour),
		Title:       "Longest wait for an upgrade when idle",
		Description: "How long Upgrade when it is done waits for running restores, copies, backups and moves before it gives up without upgrading. From 10m to 168h.",
	})
	Register(Definition{
		Key: KeyUpgradeRunningWorkMaxAge, Category: CategoryDeploys, Kind: KindDuration, Default: "24h", Apply: ApplyLive,
		CheckValue:  durationRangeCheck(time.Hour, 30*24*time.Hour),
		Title:       "Age at which running work no longer holds an upgrade",
		Description: "Work still marked as running after this long is taken as left over and no longer blocks a control plane upgrade. From 1h to 720h.",
	})
}
