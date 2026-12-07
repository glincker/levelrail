package runtimesettings

import "time"

// Connection profile keys.
const (
	KeyProfileBundleMaxBytes      = "provider_pool.profile_bundle_max_bytes"
	KeyProfilePassphraseMinLength = "provider_pool.profile_passphrase_min_length"
	// KeyNodeReleaseTTL is how long a signed node release record stays valid.
	KeyNodeReleaseTTL = "provider_pool.node_release_ttl"
	// KeyNodeReleaseReissueWindow bounds how long after the first record a release can be issued again.
	KeyNodeReleaseReissueWindow = "provider_pool.node_release_reissue_window"
)

func init() {
	// ref: 8cd6e33f6afe
	Register(Definition{
		Key: KeyProfileBundleMaxBytes, Category: CategoryExperimental, Kind: KindInt, Default: "1048576",
		Env: "APP_PROFILE_BUNDLE_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1024, 67108864),
		Title:       "Connection profiles: bundle size cap",
		Description: "Largest connection profile bundle, in bytes, that can be exported or imported. Larger files are refused before they are read.",
	})
	Register(Definition{
		Key: KeyProfilePassphraseMinLength, Category: CategoryExperimental, Kind: KindInt, Default: "12",
		Env: "APP_PROFILE_PASSPHRASE_MIN_LENGTH", Apply: ApplyLive, Risk: RiskWeakensSecurity, CheckValue: intRangeCheck(8, 256),
		Title:       "Connection profiles: sealed bundle passphrase length",
		Description: "Fewest characters a passphrase needs to export a sealed connection profile bundle. Lowering it makes a stolen sealed file easier to open.",
	})
	Register(Definition{
		Key: KeyNodeReleaseTTL, Category: CategoryExperimental, Kind: KindDuration, Default: "15m",
		Env: "APP_NODE_RELEASE_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Node handoff: release record lifetime",
		Description: "How long a signed node release record can be claimed by the receiving instance. Records are single use and expire on their own.",
	})
	Register(Definition{
		Key: KeyNodeReleaseReissueWindow, Category: CategoryExperimental, Kind: KindDuration, Default: "24h",
		Env: "APP_NODE_RELEASE_REISSUE_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 168*time.Hour),
		Title:       "Node handoff: release re-issue window",
		Description: "How long after the first release record the same release can be issued again to the same receiver, for a lost response or an expired record.",
	})
}
