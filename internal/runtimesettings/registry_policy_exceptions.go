package runtimesettings

// Deploy policy exception limits.
const (
	KeyPolicyExceptionMaxDays  = "policy.exception_max_days"
	KeyPolicyExceptionWarnDays = "policy.exception_warn_days"
)

func init() {
	// ref: c2644ffa6fe0
	Register(Definition{
		Key: KeyPolicyExceptionMaxDays, Category: CategoryDeploys, Kind: KindInt, Default: "90",
		Env: "APP_POLICY_EXCEPTION_MAX_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3650),
		Title:       "Longest policy exception",
		Description: "Most days ahead a deploy policy exception may end.",
	})
	Register(Definition{
		Key: KeyPolicyExceptionWarnDays, Category: CategoryDeploys, Kind: KindInt, Default: "7",
		Env: "APP_POLICY_EXCEPTION_WARN_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Policy exception warning",
		Description: "Days before a deploy policy exception ends that it shows as a status item.",
	})
}
