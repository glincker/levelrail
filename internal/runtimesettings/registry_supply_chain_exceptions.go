package runtimesettings

// KeyScanExceptionMaxDays caps how long a CVE exception may run.
const KeyScanExceptionMaxDays = "supply_chain.exception_max_days"

func init() {
	Register(Definition{
		Key: KeyScanExceptionMaxDays, Category: CategorySecurity, Kind: KindInt, Default: "90",
		Env: "APP_SUPPLYCHAIN_EXCEPTION_MAX_DAYS", Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		CheckValue:  intRangeCheck(1, 365),
		Title:       "Longest CVE exception",
		Description: "A CVE exception on an app's scan gate must expire, and never later than this many days from now. Exceptions are only created by an operator; none exist by default.",
	})
}
