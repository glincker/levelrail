package runtimesettings

import "strings"

// Keys of the Cloudflare hub read layer and request guard.
const (
	KeyCloudflareCacheStaleMaxSecs      = "cloudflare.cache_stale_max_secs"
	KeyCloudflareRateBudgetPer5m        = "cloudflare.rate_budget_per_5m"
	KeyCloudflareFanoutConcurrency      = "cloudflare.fanout_concurrency"
	KeyCloudflareSyncMinIntervalSecs    = "cloudflare.sync_min_interval_secs"
	KeyCloudflareBreakerFailures        = "cloudflare.breaker_failures"
	KeyCloudflareBreakerCooldownSecs    = "cloudflare.breaker_cooldown_secs"
	KeyCloudflareOverviewSectionTimeout = "cloudflare.overview_section_timeout_secs"
	KeyCloudflareFaviconMaxBytes        = "cloudflare.favicon_max_bytes"
	KeyCloudflareFaviconTTLSecs         = "cloudflare.favicon_ttl_secs"
	KeyCloudflareFaviconNegativeTTLSecs = "cloudflare.favicon_negative_ttl_secs"
)

// CloudflareCacheKinds lists the data kinds the hub read layer keeps apart, with their default TTL in seconds.
var CloudflareCacheKinds = []struct {
	Kind string
	TTL  string
	What string
}{
	{"zones", "300", "zone lists and zone details"},
	{"dns", "60", "DNS record lists and exports"},
	{"tunnels", "30", "tunnel lists and status"},
	{"certs", "600", "certificate lists"},
	{"r2", "300", "R2 buckets"},
	{"access", "300", "Access applications"},
	{"workers", "120", "Workers and Pages lists and deployments"},
	{"analytics", "300", "cache status and zone analytics"},
	{"security", "120", "zone security settings"},
	{"registrar", "3600", "registrar domains"},
	{"tokens", "300", "API tokens and their lifetimes"},
	{"overview", "60", "the Cloudflare overview"},
}

// CloudflareCacheTTLKey is the setting that holds the read TTL of one data kind.
func CloudflareCacheTTLKey(kind string) string { return "cloudflare.cache_ttl_" + kind }

func init() {
	// ref: e4b5c9e6c676
	for _, k := range CloudflareCacheKinds {
		Register(Definition{
			Key: CloudflareCacheTTLKey(k.Kind), Category: CategoryNetworking, Kind: KindInt, Default: k.TTL,
			Env: "APP_CLOUDFLARE_CACHE_TTL_" + strings.ToUpper(k.Kind), Apply: ApplyLive, CheckValue: intRangeCheck(0, 86400),
			Title:       "Cloudflare read cache: " + k.Kind,
			Description: "Seconds " + k.What + " are served from memory before Cloudflare is asked again, from 0 to 86400. 0 falls back to the hub read cache setting. A write to the same data clears it at once.",
		})
	}
	Register(Definition{
		Key: KeyCloudflareFaviconMaxBytes, Category: CategoryNetworking, Kind: KindInt, Default: "65536",
		Env: "APP_CLOUDFLARE_FAVICON_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(1024, 1048576),
		Title:       "Cloudflare zone icon size cap",
		Description: "Largest site icon, in bytes, the server downloads for a zone, from 1024 to 1048576. A bigger icon is treated as missing.",
	})
	Register(Definition{
		Key: KeyCloudflareFaviconTTLSecs, Category: CategoryNetworking, Kind: KindInt, Default: "604800",
		Env: "APP_CLOUDFLARE_FAVICON_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 2592000),
		Title:       "Cloudflare zone icon keep time",
		Description: "Seconds a fetched zone icon is kept before the site is asked again, from 60 to 2592000.",
	})
	Register(Definition{
		Key: KeyCloudflareFaviconNegativeTTLSecs, Category: CategoryNetworking, Kind: KindInt, Default: "86400",
		Env: "APP_CLOUDFLARE_FAVICON_NEGATIVE_TTL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(60, 604800),
		Title:       "Cloudflare zone icon retry delay",
		Description: "Seconds before a zone whose icon could not be fetched is tried again, from 60 to 604800.",
	})
	Register(Definition{
		Key: KeyCloudflareCacheStaleMaxSecs, Category: CategoryNetworking, Kind: KindInt, Default: "3600",
		Env: "APP_CLOUDFLARE_CACHE_STALE_MAX_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 604800),
		Title:       "Cloudflare read cache stale window",
		Description: "How long past its TTL a read may still be served immediately while it refreshes in the background, from 0 to 604800 seconds. Also the oldest copy served when Cloudflare is failing.",
	})
	Register(Definition{
		Key: KeyCloudflareRateBudgetPer5m, Category: CategoryNetworking, Kind: KindInt, Default: "600",
		Env: "APP_CLOUDFLARE_RATE_BUDGET_PER_5M", Apply: ApplyLive, CheckValue: intRangeCheck(10, 1100),
		Title:       "Cloudflare request budget",
		Description: "Requests per 5 minutes the control plane spends on one Cloudflare token, from 10 to 1100. Cloudflare allows 1200 per 5 minutes, so keep headroom for other tools.",
	})
	Register(Definition{
		Key: KeyCloudflareFanoutConcurrency, Category: CategoryNetworking, Kind: KindInt, Default: "4",
		Env: "APP_CLOUDFLARE_FANOUT_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Cloudflare per-zone fan-out",
		Description: "How many zones are read in parallel when one view needs data from every zone, from 1 to 32.",
	})
	Register(Definition{
		Key: KeyCloudflareSyncMinIntervalSecs, Category: CategoryNetworking, Kind: KindInt, Default: "30",
		Env: "APP_CLOUDFLARE_SYNC_MIN_INTERVAL_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3600),
		Title:       "Cloudflare manual sync spacing",
		Description: "Minimum seconds between two manual Sync now runs, from 0 to 3600. A sooner request is answered 429 with Retry-After. 0 turns the spacing off.",
	})
	Register(Definition{
		Key: KeyCloudflareBreakerFailures, Category: CategoryNetworking, Kind: KindInt, Default: "5",
		Env: "APP_CLOUDFLARE_BREAKER_FAILURES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Cloudflare circuit breaker threshold",
		Description: "Consecutive failed Cloudflare calls that stop further calls for the cooldown while cached data is served, from 1 to 100.",
	})
	Register(Definition{
		Key: KeyCloudflareBreakerCooldownSecs, Category: CategoryNetworking, Kind: KindInt, Default: "30",
		Env: "APP_CLOUDFLARE_BREAKER_COOLDOWN_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3600),
		Title:       "Cloudflare circuit breaker cooldown",
		Description: "Seconds the breaker stays open before one probe call is let through, from 1 to 3600.",
	})
	Register(Definition{
		Key: KeyCloudflareOverviewSectionTimeout, Category: CategoryNetworking, Kind: KindInt, Default: "8",
		Env: "APP_CLOUDFLARE_OVERVIEW_SECTION_TIMEOUT_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 120),
		Title:       "Cloudflare overview section timeout",
		Description: "Seconds each Overview section (health, drift, certificates, activity, protection) and the token lifetime list may take before it answers with an error code instead of waiting, from 1 to 120.",
	})
}
