package runtimesettings

import "time"

// Provider pool keys.
const (
	KeyProviderPoolRefreshInterval = "provider_pool.refresh_interval"
	KeyProviderPoolMinRefreshGap   = "provider_pool.min_refresh_gap"
	KeyProviderPoolCallTimeout     = "provider_pool.call_timeout"
	// KeyProviderPoolRemoveKeyAfterAdopt keeps the adoption key off machines once they joined.
	KeyProviderPoolRemoveKeyAfterAdopt = "provider_pool.remove_key_after_adopt"
	KeyProviderPoolAdoptionHistory     = "provider_pool.adoption_history"
	// KeyProviderPoolMissingAfter is how many good listings without a linked machine mark it missing.
	KeyProviderPoolMissingAfter = "provider_pool.missing_after"
)

func init() {
	// ref: 0c7a162da9eb
	Register(Definition{
		Key: KeyProviderPoolRefreshInterval, Category: CategoryExperimental, Kind: KindDuration, Default: "5m",
		Env: "APP_PROVIDER_POOL_REFRESH_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 24*time.Hour),
		Title:       "Provider pool: refresh interval",
		Description: "How often connected provider accounts are listed again to keep machine state and node links current. 0 turns the background refresh off, a manual refresh still works.",
	})
	Register(Definition{
		Key: KeyProviderPoolMinRefreshGap, Category: CategoryExperimental, Kind: KindDuration, Default: "30s",
		Env: "APP_PROVIDER_POOL_MIN_REFRESH_GAP", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, time.Hour),
		Title:       "Provider pool: minimum refresh gap",
		Description: "Fewest time between two provider listings of one account, so repeated refresh requests cannot hit the provider rate limit.",
	})
	Register(Definition{
		Key: KeyProviderPoolCallTimeout, Category: CategoryExperimental, Kind: KindDuration, Default: "20s",
		Env: "APP_PROVIDER_POOL_CALL_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 10*time.Minute),
		Title:       "Provider pool: call timeout",
		Description: "Longest wait for one provider listing before it is given up and the account is skipped for that round.",
	})
	Register(Definition{
		Key: KeyProviderPoolRemoveKeyAfterAdopt, Category: CategoryExperimental, Kind: KindBool, Default: "true",
		Env: "APP_PROVIDER_POOL_REMOVE_KEY_AFTER_ADOPT", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		Title:       "Provider pool: remove the adoption key after joining",
		Description: "Takes the install's adoption SSH key off a machine at its provider once the machine joined as a node, or the attempt failed. Turn it off only if the key must stay on the machines for later access.",
	})
	Register(Definition{
		Key: KeyProviderPoolAdoptionHistory, Category: CategoryExperimental, Kind: KindInt, Default: "50",
		Env: "APP_PROVIDER_POOL_ADOPTION_HISTORY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Provider pool: adoption jobs kept",
		Description: "How many finished adoption jobs stay listed with their per-machine results. Progress of each install stays in its SSH provisioning record.",
	})
	Register(Definition{
		Key: KeyProviderPoolMissingAfter, Category: CategoryExperimental, Kind: KindInt, Default: "3",
		Env: "APP_PROVIDER_POOL_MISSING_AFTER", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Provider pool: listings before a machine counts as missing",
		Description: "How many successful listings in a row must lack a node's linked machine before the node shows a provider warning. Failed listings never count and the node is never removed.",
	})
}
