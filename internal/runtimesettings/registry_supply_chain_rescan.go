package runtimesettings

// Scheduled rescan of running releases. Hours 0 keeps it off.
const (
	KeyScanRescanHours      = "supply_chain.rescan_hours"
	KeyScanRescanMaxPerPass = "supply_chain.rescan_max_per_pass"
)

func init() {
	Register(Definition{
		Key: KeyScanRescanHours, Category: CategorySecurity, Kind: KindInt, Default: "0",
		Env: "APP_SCAN_RESCAN_HOURS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 720),
		Title:       "Rescan running releases every (hours)",
		Description: "0 keeps it off. Otherwise each app with scanning on has its serving release rescanned from its stored SBOM about this often, never while the host is under pressure. New critical findings feed the vuln_new_critical alert rule.",
	})
	Register(Definition{
		Key: KeyScanRescanMaxPerPass, Category: CategorySecurity, Kind: KindInt, Default: "3",
		Env: "APP_SCAN_RESCAN_MAX_PER_PASS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(1, 50),
		Title:       "Most rescans per pass",
		Description: "Caps how many apps one sweep pass rescans, one scan at a time, so a large fleet is spread over several passes.",
	})
}
