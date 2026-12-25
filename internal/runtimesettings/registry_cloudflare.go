package runtimesettings

import (
	"context"
	"fmt"
	"time"
)

// Cloudflare client IP preset keys and the refresh bounds around its range list.
const (
	KeyIngressTrustedProxyPreset = "ingress.trusted_proxy_preset"
	KeyCloudflareIPsRefresh      = "ingress.cloudflare_ips_refresh"
	KeyCloudflareIPsMinRanges    = "ingress.cloudflare_ips_min_ranges"
	KeyCloudflareIPsTimeout      = "ingress.cloudflare_ips_timeout"
	KeyCloudflareIPsMaxBytes     = "ingress.cloudflare_ips_max_bytes"

	// KeyCloudflareSyncInterval and KeyCloudflareBulkStepUpThreshold tune the Cloudflare console inventory.
	KeyCloudflareSyncInterval        = "cloudflare.sync_interval"
	KeyCloudflareBulkStepUpThreshold = "cloudflare.bulk_stepup_threshold"
	// KeyCloudflareProtectConfirmMinutes is how long a protect rollout waits for confirmation before it reverts.
	KeyCloudflareProtectConfirmMinutes = "cloudflare.protect_confirm_minutes"
	// KeyCloudflareCertWarnDays is how close to expiry a Cloudflare certificate is flagged.
	KeyCloudflareCertWarnDays = "cloudflare.cert_warn_days"
	// KeyCloudflareHubReadCacheSecs is how long the Workers and Pages list is reused before Cloudflare is asked again.
	KeyCloudflareHubReadCacheSecs = "cloudflare.hub_read_cache_secs"
	// KeyCloudflareWorkersListMaxScripts caps how many scripts get a latest deployment lookup in one list.
	KeyCloudflareWorkersListMaxScripts = "cloudflare.workers_list_max_scripts"
	// KeyCloudflarePurgeMaxItems caps how many URLs, tags, hosts or prefixes one hub cache purge may name.
	KeyCloudflarePurgeMaxItems = "cloudflare.purge_max_items"
	// KeyCloudflareTokenTTLMaxDays caps how long a token minted from the hub may live.
	KeyCloudflareTokenTTLMaxDays = "cloudflare.token_ttl_max_days"
	// KeyCloudflareHubReadCacheMaxEntries caps how many reads the hub keeps in memory per kind; the oldest go first.
	KeyCloudflareHubReadCacheMaxEntries = "cloudflare.hub_read_cache_max_entries"
	// KeyCloudflareAccountZonesTTL is how long the zones listed for each connected account pick the account for a domain.
	KeyCloudflareAccountZonesTTL = "cloudflare.account_zones_ttl"
	// KeyCloudflareAccountZonesRetry spaces out zone listings for unknown domains and failing accounts.
	KeyCloudflareAccountZonesRetry = "cloudflare.account_zones_retry"
	// KeyCloudflareAnalyticsMaxDays caps the span of one zone analytics query.
	KeyCloudflareAnalyticsMaxDays = "cloudflare.analytics_max_days"
	// KeyCloudflareAnalyticsHourlyMaxDays caps the span an hourly zone analytics query may cover.
	KeyCloudflareAnalyticsHourlyMaxDays = "cloudflare.analytics_hourly_max_days"
	// KeyCloudflareActivityPageMax caps how many rows one activity page returns.
	KeyCloudflareActivityPageMax = "cloudflare.activity_page_max"
	// KeyCloudflareActivityExportMaxRows caps how many rows one activity export streams.
	KeyCloudflareActivityExportMaxRows = "cloudflare.activity_export_max_rows"
	// KeyCloudflareActivitySavedFiltersMax caps how many saved activity filters one user may keep.
	KeyCloudflareActivitySavedFiltersMax = "cloudflare.activity_saved_filters_max"

	// The drift alert keys control the cloudflare.drift event a hub sync raises when it finds drift.
	KeyCloudflareDriftAlertEnabled       = "cloudflare.drift_alert_enabled"
	KeyCloudflareDriftAlertMinTotal      = "cloudflare.drift_alert_min_total"
	KeyCloudflareDriftAlertCriticalKinds = "cloudflare.drift_alert_critical_kinds"
	KeyCloudflareDriftAlertCooldownMins  = "cloudflare.drift_alert_cooldown_mins"

	// TrustedProxyPresetNone and TrustedProxyPresetCloudflare are the preset values.
	TrustedProxyPresetNone       = "none"
	TrustedProxyPresetCloudflare = "cloudflare"
)

// syncIntervalCheck allows 0 (off) or a duration from 5m to 24h.
func syncIntervalCheck(canonical string) error {
	d, err := time.ParseDuration(canonical)
	if err != nil || (d != 0 && (d < 5*time.Minute || d > 24*time.Hour)) {
		return fmt.Errorf("value must be 0 (off) or a duration between 5m and 24h")
	}
	return nil
}

// driftKindCheck limits the critical kinds list to the kinds a sync can report.
func driftKindCheck(item string) error {
	switch item {
	case "dns", "tunnel", "access":
		return nil
	}
	return fmt.Errorf("%q must be dns, tunnel or access", item)
}

func init() {
	Register(Definition{
		Key: KeyCloudflareDriftAlertEnabled, Category: CategoryNetworking, Kind: KindBool, Default: "false",
		Env: "APP_CLOUDFLARE_DRIFT_ALERT_ENABLED", Apply: ApplyLive,
		Title:       "Cloudflare drift alert",
		Description: "Raise a cloudflare.drift event when a hub sync finds drift, so alert routes and event webhooks can notify you. One event per sync, counts only.",
	})
	Register(Definition{
		Key: KeyCloudflareDriftAlertMinTotal, Category: CategoryNetworking, Kind: KindInt, Default: "1",
		Env: "APP_CLOUDFLARE_DRIFT_ALERT_MIN_TOTAL", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Cloudflare drift alert threshold",
		Description: "How many drifted objects in total a sync needs before the drift event is raised as a warning, from 1 to 1000.",
	})
	Register(Definition{
		Key: KeyCloudflareDriftAlertCriticalKinds, Category: CategoryNetworking, Kind: KindStringList, Default: "",
		Env: "APP_CLOUDFLARE_DRIFT_ALERT_CRITICAL_KINDS", Apply: ApplyLive, CheckItem: driftKindCheck,
		Title:       "Cloudflare drift critical kinds",
		Description: "Kinds from dns, tunnel and access where any drift raises the event as critical, whatever the threshold. Empty means none.",
	})
	Register(Definition{
		Key: KeyCloudflareDriftAlertCooldownMins, Category: CategoryNetworking, Kind: KindInt, Default: "60",
		Env: "APP_CLOUDFLARE_DRIFT_ALERT_COOLDOWN_MINS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1440),
		Title:       "Cloudflare drift alert cooldown",
		Description: "Minutes before the same drift counts raise the event again, from 1 to 1440. A change in the total or in the per kind counts raises it at once.",
	})
	Register(Definition{
		Key: KeyCloudflareSyncInterval, Category: CategoryNetworking, Kind: KindDuration, Default: "15m",
		Env: "APP_CLOUDFLARE_SYNC_INTERVAL", Apply: ApplyLive, CheckValue: syncIntervalCheck,
		Title:       "Cloudflare inventory sync interval",
		Description: "How often Levelrail copies zones, DNS records and tunnels from Cloudflare into its inventory to show what it manages and to spot drift, from 5m to 24h. 0 turns the periodic sync off; a sync can still be started by hand. A changed value applies on the next check, no restart.",
	})
	Register(Definition{
		Key: KeyCloudflareBulkStepUpThreshold, Category: CategoryNetworking, Kind: KindInt, Default: "25",
		Env: "APP_CLOUDFLARE_BULK_STEPUP_THRESHOLD", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Cloudflare bulk change step-up threshold",
		Description: "Changes to this many Cloudflare records or more in one action ask for a fresh sign-in confirmation first, from 1 to 10000.",
	})
	Register(Definition{
		Key: KeyCloudflareProtectConfirmMinutes, Category: CategoryNetworking, Kind: KindInt, Default: "10",
		Env: "APP_CLOUDFLARE_PROTECT_CONFIRM_MINUTES", Apply: ApplyLive, CheckValue: intRangeCheck(2, 120),
		Title:       "Cloudflare protect confirmation window",
		Description: "Minutes a protect rollout waits for you to confirm access works through the new hostname before it reverts the change, from 2 to 120.",
	})
	Register(Definition{
		Key: KeyCloudflareCertWarnDays, Category: CategoryNetworking, Kind: KindInt, Default: "30",
		Env: "APP_CLOUDFLARE_CERT_WARN_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Cloudflare certificate expiry warning",
		Description: "Days before a Cloudflare edge or origin certificate expires that the Certificates tab marks it as expiring, from 1 to 365.",
	})
	Register(Definition{
		Key: KeyCloudflareHubReadCacheSecs, Category: CategoryNetworking, Kind: KindInt, Default: "60",
		Env: "APP_CLOUDFLARE_HUB_READ_CACHE_SECS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 3600),
		Title:       "Cloudflare hub read cache",
		Description: "Seconds the Workers and Pages list, zone analytics and zone names are reused before Cloudflare is asked again, from 0 to 3600. 0 turns the cache off. A rollback clears it.",
	})
	Register(Definition{
		Key: KeyCloudflareWorkersListMaxScripts, Category: CategoryNetworking, Kind: KindInt, Default: "200",
		Env: "APP_CLOUDFLARE_WORKERS_LIST_MAX_SCRIPTS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 2000),
		Title:       "Cloudflare Workers list script cap",
		Description: "How many scripts in the Workers list get a latest deployment lookup, from 1 to 2000. Scripts beyond it are still listed without one.",
	})
	Register(Definition{
		Key: KeyCloudflarePurgeMaxItems, Category: CategoryNetworking, Kind: KindInt, Default: "500",
		Env: "APP_CLOUDFLARE_PURGE_MAX_ITEMS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 10000),
		Title:       "Cloudflare cache purge size",
		Description: "How many URLs, tags, hosts or prefixes one hub cache purge may name, from 1 to 10000. Larger purges are split into Cloudflare sized calls.",
	})
	Register(Definition{
		Key: KeyCloudflareTokenTTLMaxDays, Category: CategoryNetworking, Kind: KindInt, Default: "90",
		Env: "APP_CLOUDFLARE_TOKEN_TTL_MAX_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Cloudflare minted token lifetime",
		Description: "The longest lifetime, in days from 1 to 365, of a token minted from the hub. A mint without a lifetime gets this value, so a minted token always expires.",
	})
	Register(Definition{
		Key: KeyCloudflareHubReadCacheMaxEntries, Category: CategoryNetworking, Kind: KindInt, Default: "1024",
		Env: "APP_CLOUDFLARE_HUB_READ_CACHE_MAX_ENTRIES", Apply: ApplyLive, CheckValue: intRangeCheck(16, 100000),
		Title:       "Cloudflare hub read cache size",
		Description: "How many zone names and analytics ranges the hub keeps in memory at once, from 16 to 100000. The oldest entry is dropped first.",
	})
	Register(Definition{
		Key: KeyCloudflareAccountZonesTTL, Category: CategoryNetworking, Kind: KindDuration, Default: "15m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Cloudflare account zone list lifetime",
		Description: "How long the zones listed for each connected Cloudflare account are used to pick the account for a domain before they are listed again, from 1m to 24h. Replacing a token clears its list at once.",
	})
	Register(Definition{
		Key: KeyCloudflareAccountZonesRetry, Category: CategoryNetworking, Kind: KindDuration, Default: "1m",
		Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title:       "Cloudflare account zone list retry",
		Description: "The shortest time between two listings of every connected Cloudflare account for a domain none of them is known to hold, and before an account whose listing failed is asked again, from 10s to 1h. A zone added at Cloudflare can take this long to be found.",
	})
	Register(Definition{
		Key: KeyCloudflareAnalyticsMaxDays, Category: CategoryNetworking, Kind: KindInt, Default: "30",
		Env: "APP_CLOUDFLARE_ANALYTICS_MAX_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 365),
		Title:       "Cloudflare zone analytics range",
		Description: "The longest span one zone analytics query may cover, from 1 to 365 days.",
	})
	Register(Definition{
		Key: KeyCloudflareAnalyticsHourlyMaxDays, Category: CategoryNetworking, Kind: KindInt, Default: "3",
		Env: "APP_CLOUDFLARE_ANALYTICS_HOURLY_MAX_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 31),
		Title:       "Cloudflare hourly analytics range",
		Description: "The longest span that gets hourly buckets, from 1 to 31 days. Longer ranges use daily buckets and an hourly request for them is refused.",
	})
	Register(Definition{
		Key: KeyCloudflareActivityPageMax, Category: CategoryNetworking, Kind: KindInt, Default: "100",
		Env: "APP_CLOUDFLARE_ACTIVITY_PAGE_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(10, 1000),
		Title:       "Cloudflare activity page size",
		Description: "The most rows one page of the hub activity feed returns, from 10 to 1000. A larger limit in the request is cut to this.",
	})
	Register(Definition{
		Key: KeyCloudflareActivityExportMaxRows, Category: CategoryNetworking, Kind: KindInt, Default: "10000",
		Env: "APP_CLOUDFLARE_ACTIVITY_EXPORT_MAX_ROWS", Apply: ApplyLive, CheckValue: intRangeCheck(100, 1000000),
		Title:       "Cloudflare activity export size",
		Description: "The most rows one hub activity export (CSV or NDJSON) streams, from 100 to 1000000. A cut export is flagged in its response headers.",
	})
	Register(Definition{
		Key: KeyCloudflareActivitySavedFiltersMax, Category: CategoryNetworking, Kind: KindInt, Default: "20",
		Env: "APP_CLOUDFLARE_ACTIVITY_SAVED_FILTERS_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(1, 200),
		Title:       "Cloudflare saved activity filters",
		Description: "How many saved activity filters each user may keep, from 1 to 200. Saving past it is refused until one is deleted.",
	})
	Register(Definition{
		Key: KeyIngressTrustedProxyPreset, Category: CategoryNetworking, Kind: KindString, Default: TrustedProxyPresetNone,
		Env: "APP_INGRESS_TRUSTED_PROXY_PRESET", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		AllowedStrings: []string{TrustedProxyPresetNone, TrustedProxyPresetCloudflare},
		StrengthOrder:  []string{TrustedProxyPresetCloudflare, TrustedProxyPresetNone},
		Title:          "Trusted proxy preset",
		Description:    "cloudflare makes the ingress take the visitor address from CF-Connecting-IP, but only when the connection comes from Cloudflare's published ranges (kept current in the background); a spoofed header from any other peer is ignored. Any Cloudflare customer can reach your server through a proxied record of their own, so this does not prove a request came through your zone. APP_INGRESS_TRUSTED_PROXIES entries stay trusted as well.",
	})
	Register(Definition{
		Key: KeyCloudflareIPsRefresh, Category: CategoryNetworking, Kind: KindDuration, Default: "24h",
		Env: "APP_CLOUDFLARE_IPS_REFRESH", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Hour, 30*24*time.Hour),
		Title:       "Cloudflare ranges refresh interval",
		Description: "How often the Cloudflare address list is fetched from Cloudflare's official endpoint, from 1h to 720h. The list shipped in the binary is used until the first fetch succeeds, and the last good list is kept when a fetch fails.",
	})
	Register(Definition{
		Key: KeyCloudflareIPsMinRanges, Category: CategoryNetworking, Kind: KindInt, Default: "10",
		Env: "APP_CLOUDFLARE_IPS_MIN_RANGES", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "Cloudflare ranges sanity floor",
		Description: "A fetched Cloudflare list with fewer ranges than this is treated as truncated and ignored, so a bad answer cannot shrink the trusted set.",
	})
	Register(Definition{
		Key: KeyCloudflareIPsTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "15s",
		Env: "APP_CLOUDFLARE_IPS_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Second, 2*time.Minute),
		Title:       "Cloudflare ranges fetch timeout",
		Description: "How long one fetch of the Cloudflare address list may take, from 1s to 2m.",
	})
	Register(Definition{
		Key: KeyCloudflareIPsMaxBytes, Category: CategoryNetworking, Kind: KindInt, Default: "1048576",
		Env: "APP_CLOUDFLARE_IPS_MAX_BYTES", Apply: ApplyLive, CheckValue: intRangeCheck(4096, 16<<20),
		Title:       "Cloudflare ranges answer size limit",
		Description: "Largest answer in bytes accepted from the Cloudflare address endpoint, from 4096 to 16 MiB.",
	})
}

// TrustedProxyPreset returns the stored preset, falling back to none for any unknown value.
func (s *Service) TrustedProxyPreset(ctx context.Context) string {
	if s.String(ctx, KeyIngressTrustedProxyPreset) == TrustedProxyPresetCloudflare {
		return TrustedProxyPresetCloudflare
	}
	return TrustedProxyPresetNone
}
