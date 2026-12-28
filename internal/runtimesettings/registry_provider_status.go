package runtimesettings

// KeyProviderStatusEnabled is the off switch for offline installs.
const KeyProviderStatusEnabled = "provider_status.enabled"

func init() {
	// ref: 10d744aab013
	Register(Definition{
		Key: KeyProviderStatusEnabled, Category: CategoryObservability, Kind: KindBool, Default: "true",
		Env: "APP_PROVIDER_STATUS_ENABLED", Apply: ApplyLive,
		Title:       "Show provider outages",
		Description: "Reads the public status pages of the providers you have connected (GitHub, Cloudflare, DigitalOcean). Turn off on offline installs.",
	})
}
