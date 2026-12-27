package runtimesettings

import "time"

// KeyNodesBaselineInterval paces the main server's drift snapshot.
const KeyNodesBaselineInterval = "nodes.baseline_interval"

func init() {
	// ref: 62d7a3be7c92
	Register(Definition{
		Key: KeyNodesBaselineInterval, Category: CategorySecurity, Kind: KindDuration, Default: "1h",
		Env: "APP_NODES_BASELINE_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Minute, 7*24*time.Hour),
		Title:       "Server drift snapshot interval",
		Description: "How often the main server records hashes of its SSH, Docker, account, key, firewall and cron configuration to compare with the accepted baseline.",
	})
}
