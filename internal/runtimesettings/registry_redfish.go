package runtimesettings

import "time"

// Redfish settings. BMC logins live in secret storage.
const (
	KeyRedfishTimeout = "redfish.timeout"
	KeyRedfishEvents  = "redfish.event_limit"
)

func init() {
	// ref: ee1550cc2c22
	Register(Definition{Key: KeyRedfishTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "20s", Apply: ApplyLive,
		Env: "APP_REDFISH_TIMEOUT", CheckValue: durationRangeCheck(2*time.Second, 2*time.Minute),
		Title: "BMC timeout", Description: "How long one request to a server management controller may take, from 2s to 2m."})
	Register(Definition{Key: KeyRedfishEvents, Category: CategoryNetworking, Kind: KindInt, Default: "20", Apply: ApplyLive,
		Env: "APP_REDFISH_EVENT_LIMIT", CheckValue: intRangeCheck(1, 200),
		Title: "BMC events shown", Description: "How many of the newest management controller log entries are returned."})
}
