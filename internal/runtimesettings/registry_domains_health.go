package runtimesettings

// Keys of the domain detail health probe.
const (
	KeyDomainsHealthProbeTTLSecs     = "domains.health_probe_ttl_secs"
	KeyDomainsHealthProbeTimeoutSecs = "domains.health_probe_timeout_secs"
	KeyDomainsDetailActivityRows     = "domains.detail_activity_rows"
)

func init() {
	// ref: f073400ecea5
	Register(Definition{
		Key: KeyDomainsHealthProbeTTLSecs, Category: CategoryNetworking, Kind: KindInt, Default: "300",
		Env: "APP_DOMAINS_HEALTH_PROBE_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(30, 86400),
		Title:       "Domain health probe interval",
		Description: "Seconds a domain's reachability result is served before the server probes it again in the background, from 30 to 86400.",
	})
	Register(Definition{
		Key: KeyDomainsHealthProbeTimeoutSecs, Category: CategoryNetworking, Kind: KindInt, Default: "6",
		Env: "APP_DOMAINS_HEALTH_PROBE_TIMEOUT_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(2, 60),
		Title:       "Domain health probe timeout",
		Description: "Total seconds one domain reachability probe may take, from 2 to 60.",
	})
	Register(Definition{
		Key: KeyDomainsDetailActivityRows, Category: CategoryNetworking, Kind: KindInt, Default: "10",
		Env: "APP_DOMAINS_DETAIL_ACTIVITY_ROWS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Domain detail activity rows",
		Description: "How many recent activity rows the domain detail page shows, from 1 to 100. Read on every request.",
	})
}
