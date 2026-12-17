package runtimesettings

// Served certificate check: what every routed host really serves.
const (
	KeyTLSServedCheckIntervalMinutes = "tls.served_check.interval_minutes"
	KeyTLSServedCheckTimeoutSeconds  = "tls.served_check.timeout_seconds"
	KeyTLSServedCheckMaxHosts        = "tls.served_check.max_hosts"
)

func init() {
	// ref: 2399eb769400
	Register(Definition{
		Key: KeyTLSServedCheckIntervalMinutes, Category: CategoryNetworking, Kind: KindInt, Default: "360", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 10080),
		Title:       "Served certificate check interval",
		Description: "Minutes between checks of the certificate every routed host serves. 0 turns the scheduled check off.",
	})
	Register(Definition{
		Key: KeyTLSServedCheckTimeoutSeconds, Category: CategoryNetworking, Kind: KindInt, Default: "10", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 60),
		Title:       "Served certificate check timeout",
		Description: "Seconds to wait for one host's handshake. From 1 to 60.",
	})
	Register(Definition{
		Key: KeyTLSServedCheckMaxHosts, Category: CategoryNetworking, Kind: KindInt, Default: "500", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 5000),
		Title:       "Served certificate check host limit",
		Description: "Most hosts checked in one cycle. From 1 to 5000.",
	})
}
