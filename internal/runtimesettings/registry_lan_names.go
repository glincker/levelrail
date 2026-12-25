package runtimesettings

import "time"

// App names under .local. The switch and the approved names are not here: they have their own API.
const (
	KeyLANNamesRefreshInterval = "networking.lan_names_refresh_interval"
	KeyLANNamesConflictRetry   = "networking.lan_names_conflict_retry"
)

func init() {
	// ref: be4ed7874463
	Register(Definition{
		Key: KeyLANNamesRefreshInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "15s",
		Env: "APP_LAN_NAMES_REFRESH_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Second, time.Hour),
		Title:       "Local network names refresh interval",
		Description: "How often the answered .local names are compared with the app domains and the networks of this server, from 5s to 1h.",
	})
	Register(Definition{
		Key: KeyLANNamesConflictRetry, Category: CategoryNetworking, Kind: KindDuration, Default: "5m",
		Env: "APP_LAN_NAMES_CONFLICT_RETRY", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, 24*time.Hour),
		Title:       "Local network name conflict retry",
		Description: "How long a .local name that another device already uses rests before this server asks for it again, from 10s to 24h.",
	})
}
