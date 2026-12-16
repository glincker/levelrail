package runtimesettings

// Certificate renewal watch: how often it compares and what it reports.
const (
	KeyTLSRenewalWatchIntervalSeconds = "tls.renewal_watch.interval_seconds"
	KeyTLSRenewalWatchInternal        = "tls.renewal_watch.include_internal"
	KeyTLSRenewalWatchMaxEvents       = "tls.renewal_watch.max_events_per_scan"
)

func init() {
	// ref: e7320367f654
	Register(Definition{
		Key: KeyTLSRenewalWatchIntervalSeconds, Category: CategoryNetworking, Kind: KindInt, Default: "300", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 86400),
		Title:       "Certificate renewal watch interval",
		Description: "Seconds between checks for renewed certificates, which start cert.renewed webhooks and pipelines. 0 turns them off.",
	})
	Register(Definition{
		Key: KeyTLSRenewalWatchInternal, Category: CategoryNetworking, Kind: KindBool, Default: "false", Apply: ApplyLive,
		Title:       "Report internal certificate renewals",
		Description: "Also send cert.renewed for internal CA and self-signed certificates, which can rotate many times a day.",
	})
	Register(Definition{
		Key: KeyTLSRenewalWatchMaxEvents, Category: CategoryNetworking, Kind: KindInt, Default: "50", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 5000),
		Title:       "Certificate renewal events per check",
		Description: "Most cert.renewed events sent in one check, the rest follow in later checks. From 1 to 5000.",
	})
}
