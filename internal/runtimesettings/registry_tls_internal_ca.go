package runtimesettings

// Links that let a phone fetch the internal CA certificate without signing in.
const (
	KeyTLSInternalCALinkMinutes    = "tls.internal_ca.link_minutes"
	KeyTLSInternalCALinkRatePerMin = "tls.internal_ca.link_rate_per_minute"
)

func init() {
	// ref: 50ef15737b79
	Register(Definition{
		Key: KeyTLSInternalCALinkMinutes, Category: CategoryNetworking, Kind: KindInt, Default: "15", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 1440),
		Title:       "Internal CA phone link lifetime",
		Description: "Minutes a phone link to the internal CA certificate keeps working. From 1 to 1440.",
	})
	Register(Definition{
		Key: KeyTLSInternalCALinkRatePerMin, Category: CategoryNetworking, Kind: KindInt, Default: "30", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 600),
		Title:       "Internal CA link requests per minute",
		Description: "Internal CA link requests one client address may make a minute. From 1 to 600.",
	})
}
