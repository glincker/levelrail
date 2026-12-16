package runtimesettings

// KeyTLSRenewalWatchIntervalSeconds is how often certificates are compared for renewals.
const KeyTLSRenewalWatchIntervalSeconds = "tls.renewal_watch.interval_seconds"

func init() {
	Register(Definition{
		Key: KeyTLSRenewalWatchIntervalSeconds, Category: CategoryNetworking, Kind: KindInt, Default: "300", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 86400),
		Title:       "Certificate renewal watch interval",
		Description: "Seconds between checks for renewed certificates, which start cert.renewed webhooks and pipelines. 0 turns them off.",
	})
}
