package runtimesettings

// KeyHetznerCacheTTLSecs is how long a Hetzner inventory list is served from memory.
const KeyHetznerCacheTTLSecs = "hetzner.cache_ttl_secs"

func init() {
	// ref: f05328ef8e1f
	Register(Definition{
		Key: KeyHetznerCacheTTLSecs, Category: CategoryNetworking, Kind: KindInt, Default: "60",
		Env: "APP_HETZNER_CACHE_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 86400),
		Title:       "Hetzner read cache",
		Description: "Seconds Hetzner Cloud inventory lists are served from memory before Hetzner is asked again, from 0 to 86400. 0 asks Hetzner on every read. Connecting or disconnecting clears it at once.",
	})
}
