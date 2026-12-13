package runtimesettings

// Entry cap on one egress allowlist and the status page archive depth.
const (
	KeyDNSEgressMaxEntries     = "dns.egress_max_entries"
	DNSEgressMaxEntriesDefault = 256
	DNSEgressMaxEntriesMin     = 1
	DNSEgressMaxEntriesMax     = 4096

	KeyStatusHistoryDays     = "statuspage.history_days"
	StatusHistoryDaysDefault = 90
	StatusHistoryDaysMin     = 1
	StatusHistoryDaysMax     = 3650
)

func init() {
	// ref: 17f9815423a0
	Register(Definition{
		Key: KeyDNSEgressMaxEntries, Category: CategoryObservability, Kind: KindInt, Default: "256",
		Env: "LEVELRAIL_DNS_EGRESS_MAX_ENTRIES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(DNSEgressMaxEntriesMin, DNSEgressMaxEntriesMax),
		Title:       "Egress allowlist entry cap",
		Description: "Most entries one egress allowlist may hold. A longer list is refused, since every entry becomes firewall state in the sidecar.",
	})
	Register(Definition{
		Key: KeyStatusHistoryDays, Category: CategoryObservability, Kind: KindInt, Default: "90",
		Env: "APP_STATUS_HISTORY_DAYS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(StatusHistoryDaysMin, StatusHistoryDaysMax),
		Title:       "Status page history depth",
		Description: "How many days of incidents and maintenance the public status page archive reaches back. Applies live.",
	})
}
