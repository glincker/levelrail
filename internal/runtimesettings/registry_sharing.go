package runtimesettings

import "time"

// Settings for read-only share links to one deploy log.
const (
	KeySharingDeployLogs       = "sharing.deploy_logs_enabled"
	KeySharingMaxTTL           = "sharing.max_ttl"
	KeySharingViewRatePerMin   = "sharing.view_rate_per_minute"
	KeySharingViewAuditWindow  = "sharing.view_audit_window"
	sharingViewRateCeil        = 6000
	sharingViewAuditWindowLow  = time.Minute
	sharingViewAuditWindowHigh = 24 * time.Hour
)

func init() {
	// ref: 4ba4f1e18472
	Register(Definition{
		Key: KeySharingDeployLogs, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_SHARING_DEPLOY_LOGS_ENABLED", Apply: ApplyLive, Risk: RiskWeakensSecurity, TrueIsWeaker: true,
		Title:       "Sharing: deploy log links",
		Description: "Allows admins to create expiring, revocable links to one deploy log that anyone holding the link can read without signing in. Secrets and the app's env values are masked. Turning it off disables every existing link.",
	})
	Register(Definition{
		Key: KeySharingMaxTTL, Category: CategorySecurity, Kind: KindDuration, Default: "24h",
		Env: "APP_SHARING_MAX_TTL", Apply: ApplyLive, CheckValue: durationRangeCheck(5*time.Minute, 168*time.Hour),
		Title:       "Sharing: longest link lifetime",
		Description: "The longest lifetime a share link may be created with, from 5m to 168h. Longer requests are refused.",
	})
	registerLimit(Definition{
		Key: KeySharingViewRatePerMin, Category: CategorySecurity, Default: "30", Env: "APP_SHARING_VIEW_RATE_PER_MINUTE", Apply: ApplyLive,
		Title:       "Sharing: views per minute",
		Description: "Most views of share links one client address may make per minute, from 1 to 6000.",
	}, 1, sharingViewRateCeil)
	Register(Definition{
		Key: KeySharingViewAuditWindow, Category: CategorySecurity, Kind: KindDuration, Default: "10m",
		Env: "APP_SHARING_VIEW_AUDIT_WINDOW", Apply: ApplyLive, CheckValue: durationRangeCheck(sharingViewAuditWindowLow, sharingViewAuditWindowHigh),
		Title:       "Sharing: view audit window",
		Description: "Views of one share link inside this window write a single audit entry, from 1m to 24h.",
	})
}
