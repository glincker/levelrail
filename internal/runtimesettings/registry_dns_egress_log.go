package runtimesettings

// Row cap for the persisted egress dry run log.
const (
	KeyDNSEgressLogMaxRows = "dns.egress_log_max_rows"
	DNSEgressLogMaxRowsMin = 100
	DNSEgressLogMaxRowsMax = 1000000
)

func init() {
	Register(Definition{
		Key: KeyDNSEgressLogMaxRows, Category: CategoryObservability, Kind: KindInt, Default: "50000",
		Env: "LEVELRAIL_DNS_EGRESS_LOG_MAX_ROWS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(DNSEgressLogMaxRowsMin, DNSEgressLogMaxRowsMax),
		Title:       "Egress dry run log row cap",
		Description: "Most rows the persisted egress dry run log keeps. Age is bounded by the query log retention hours. The oldest rows go first.",
	})
}
