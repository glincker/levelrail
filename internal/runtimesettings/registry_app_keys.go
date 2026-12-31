package runtimesettings

// Keys for API keys on app domains.
const (
	KeyAppKeysMaxPerDomain       = "ingress.app_keys.max_per_domain"
	KeyAppKeysDefaultRPM         = "ingress.app_keys.default_rpm"
	KeyAppKeysRotateGraceHours   = "ingress.app_keys.rotate_grace_hours"
	KeyAppKeysFlushSeconds       = "ingress.app_keys.flush_seconds"
	KeyAppKeysUsageRetentionDays = "ingress.app_keys.usage_retention_days"
)

func init() {
	Register(Definition{
		Key: KeyAppKeysMaxPerDomain, Category: CategoryNetworking, Kind: KindInt, Default: "100",
		Env: "APP_INGRESS_APP_KEYS_MAX_PER_DOMAIN", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1000),
		Title:       "API keys per domain",
		Description: "Most working API keys one domain can hold, from 1 to 1000.",
	})
	Register(Definition{
		Key: KeyAppKeysDefaultRPM, Category: CategoryNetworking, Kind: KindInt, Default: "60",
		Env: "APP_INGRESS_APP_KEYS_DEFAULT_RPM", Apply: ApplyLive, CheckValue: intRangeCheck(1, 100000),
		Title:       "Default API key rate limit",
		Description: "Requests per minute for a new API key created without its own limit.",
	})
	Register(Definition{
		Key: KeyAppKeysRotateGraceHours, Category: CategoryNetworking, Kind: KindInt, Default: "24",
		Env: "APP_INGRESS_APP_KEYS_ROTATE_GRACE_HOURS", Apply: ApplyLive, CheckValue: intRangeCheck(0, 720),
		Title:       "API key rotation overlap (hours)",
		Description: "How long a rotated key keeps working beside its replacement. 0 stops it at once.",
	})
	Register(Definition{
		Key: KeyAppKeysFlushSeconds, Category: CategoryNetworking, Kind: KindInt, Default: "30",
		Env: "APP_INGRESS_APP_KEYS_FLUSH_SECONDS", Apply: ApplyLive, CheckValue: intRangeCheck(5, 600),
		Title:       "API key usage save interval (seconds)",
		Description: "How often request counts are written. Counts not yet written are lost if the server stops abruptly.",
	})
	Register(Definition{
		Key: KeyAppKeysUsageRetentionDays, Category: CategoryRetention, Kind: KindInt, Default: "90",
		Env: "APP_INGRESS_APP_KEYS_USAGE_RETENTION_DAYS", Apply: ApplyLive, CheckValue: intRangeCheck(1, 3650),
		Title:       "API key usage history (days)",
		Description: "Daily request counts older than this are deleted.",
	})
}
