package runtimesettings

import "time"

// Server configuration snapshot tunables.
const (
	KeyHostConfigInterval = "host_config.interval"
	KeyHostConfigRetain   = "host_config.retain"
	KeyHostConfigMaxFile  = "host_config.max_file_bytes"
)

func init() {
	// ref: 4ff70de64a42
	Register(Definition{
		Key: KeyHostConfigInterval, Category: CategoryDeploys, Kind: KindDuration, Default: "24h", Env: "APP_HOST_CONFIG_INTERVAL", Apply: ApplyLive,
		CheckValue: durationRangeCheck(0, 30*24*time.Hour), Title: "Server config snapshot interval",
		Description: "How often the server's configuration files are captured. 0 turns scheduled captures off.",
	})
	registerLimitInt(KeyHostConfigRetain, "APP_HOST_CONFIG_RETAIN", "30", "Server config snapshots kept",
		"Distinct configuration snapshots kept, from 1 to 1000.", 1, 1000)
	registerLimitInt(KeyHostConfigMaxFile, "APP_HOST_CONFIG_MAX_FILE_BYTES", "262144", "Server config file size limit",
		"Larger configuration files are left out, from 1024 to 8388608 bytes.", 1024, 8388608)
}
