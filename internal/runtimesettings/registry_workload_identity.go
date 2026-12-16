package runtimesettings

import "time"

const (
	// KeyIdentityRefreshInterval is how often the identity worker re-checks which apps need a fresh token.
	KeyIdentityRefreshInterval = "identity.refresh_interval"
	// KeyIdentityTokenTTL is the lifetime of a workload identity token when the app sets none.
	KeyIdentityTokenTTL = "identity.token_ttl"
	// KeyIdentityMountPath is where an app's identity directory appears inside its container.
	KeyIdentityMountPath = "identity.mount_path"
)

const (
	minIdentityInterval = 5 * time.Second
	maxIdentityInterval = time.Hour
	minIdentityTTL      = time.Minute
	maxIdentityTTL      = 24 * time.Hour
)

func init() {
	// ref: 1f9a49b7bde7
	// ref: 9be41d0c6a73
	Register(Definition{
		Key: KeyIdentityRefreshInterval, Category: CategorySecurity, Kind: KindDuration, Default: "30s",
		Env: "APP_IDENTITY_REFRESH_INTERVAL", Apply: ApplyLive, CheckValue: durationRangeCheck(minIdentityInterval, maxIdentityInterval),
		Title:       "Identity refresh check",
		Description: "How often the control plane looks for app identity tokens that passed 80 percent of their lifetime, from 5s to 1h.",
	})
	Register(Definition{
		Key: KeyIdentityTokenTTL, Category: CategorySecurity, Kind: KindDuration, Default: "15m",
		Env: "APP_IDENTITY_TOKEN_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(minIdentityTTL, maxIdentityTTL),
		Title:       "Identity token lifetime",
		Description: "How long an app identity token is valid when the app sets no lifetime of its own, from 1m to 24h.",
	})
	Register(Definition{
		Key: KeyIdentityMountPath, Category: CategorySecurity, Kind: KindString, Default: "/var/run/levelrail/identity",
		Env: "APP_IDENTITY_MOUNT_PATH", Apply: ApplyLive,
		Title:       "Identity mount path",
		Description: "Absolute path inside the container where an app with workload identity finds its token files, read only; applies on the next deploy.",
	})
}
