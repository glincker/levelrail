package runtimesettings

// KeyScanGateOnFailure picks what a blocking scan gate does when the scan cannot finish.
const KeyScanGateOnFailure = "supply_chain.gate_on_scan_failure"

func init() {
	Register(Definition{
		Key: KeyScanGateOnFailure, Category: CategorySecurity, Kind: KindString, Default: "open",
		Env: "APP_SUPPLYCHAIN_GATE_ON_SCAN_FAILURE", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		AllowedStrings: []string{"open", "closed"}, StrengthOrder: []string{"open", "closed"},
		Title:       "Scan gate when the scan fails",
		Description: "open (default) lets a release through when the scanner fails, times out or returns an unreadable report. closed blocks it for apps whose gate is block_on_critical or block_on_high, and counts unknown severities as critical. The one-shot override still lets a release through.",
	})
}
