package runtimesettings

// Row cap for the persisted egress dry run log.
const (
	KeyDNSEgressLogMaxRows = "dns.egress_log_max_rows"
	DNSEgressLogMaxRowsMin = 100
	DNSEgressLogMaxRowsMax = 1000000

	KeyDNSEgressMaxPortSpan     = "dns.egress_max_port_span"
	DNSEgressMaxPortSpanDefault = 1024
	DNSEgressMaxPortSpanMin     = 1
	DNSEgressMaxPortSpanMax     = 65535
)

func init() {
	Register(Definition{
		Key: KeyDNSEgressLogMaxRows, Category: CategoryObservability, Kind: KindInt, Default: "50000",
		Env: "LEVELRAIL_DNS_EGRESS_LOG_MAX_ROWS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(DNSEgressLogMaxRowsMin, DNSEgressLogMaxRowsMax),
		Title:       "Egress dry run log row cap",
		Description: "Most rows the saved egress dry run log keeps, and separately its hourly name counters. Age is bounded by the query log retention hours. The oldest rows go first.",
	})
	Register(Definition{
		Key: KeyDNSEgressMaxPortSpan, Category: CategoryObservability, Kind: KindInt, Default: "1024",
		Env: "LEVELRAIL_DNS_EGRESS_MAX_PORT_SPAN", Apply: ApplyLive,
		CheckValue:  intRangeCheck(DNSEgressMaxPortSpanMin, DNSEgressMaxPortSpanMax),
		Title:       "Egress allowlist port range span",
		Description: "Most ports one egress allowlist entry may cover. Each port becomes one firewall set member per resolved address.",
	})
}
