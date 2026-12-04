package runtimesettings

// KeyRegistryMatchCredentialsByHost lets image pulls pick a saved credential by registry host.
const KeyRegistryMatchCredentialsByHost = "registry.match_credentials_by_host"

func init() {
	// ref: 8498093ddd70
	Register(Definition{
		Key: KeyRegistryMatchCredentialsByHost, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_REGISTRY_MATCH_CREDENTIALS_BY_HOST", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Match registry credentials by image host",
		Description: "When on, an app with no registry credential attached pulls with the oldest saved credential for its image's registry host, so any app can pull what that credential can read. Off by default. The environment variable only seeds the default.",
	})
}
