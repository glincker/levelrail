package runtimesettings

// KeyDigitalOceanCacheTTLSecs is how long a DigitalOcean inventory list is served from memory.
const KeyDigitalOceanCacheTTLSecs = "digitalocean.cache_ttl_secs"

func init() {
	// ref: 22c5de64eafe
	Register(Definition{
		Key: KeyDigitalOceanCacheTTLSecs, Category: CategoryNetworking, Kind: KindInt, Default: "60",
		Env: "APP_DIGITALOCEAN_CACHE_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 86400),
		Title:       "DigitalOcean read cache",
		Description: "Seconds DigitalOcean inventory lists are served from memory before DigitalOcean is asked again, from 0 to 86400. 0 asks DigitalOcean on every read. Connecting or disconnecting clears it at once.",
	})
}
