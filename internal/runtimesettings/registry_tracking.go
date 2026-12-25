package runtimesettings

import "time"

// Error tracking and analytics connections. Env values only seed the defaults.
const (
	KeyTrackingAllowPrivate   = "tracking.allow_private_networks"
	KeyTrackingClaimLease     = "tracking.claim_lease"
	KeyTrackingCreateCooldown = "tracking.create_cooldown"
	KeyTrackingErrorWindow    = "tracking.error_window"
	KeyTrackingMaxAttempts    = "tracking.max_attempts"
	KeyTrackingPassLimit      = "tracking.pass_limit"
	KeyTrackingRequestTimeout = "tracking.request_timeout"
	KeyTrackingRetryBase      = "tracking.retry_base"
	KeyTrackingRetryMax       = "tracking.retry_max"
	KeyTrackingSyncInterval   = "tracking.sync_interval"
)

func init() {
	// ref: 4a808fb1db21
	Register(Definition{
		Key: KeyTrackingAllowPrivate, Category: CategoryObservability, Kind: KindBool, Default: "false", Env: "APP_TRACKING_ALLOW_PRIVATE_NETWORKS",
		Apply: ApplyLive, Risk: RiskWeakensSecurity, Title: "Error tracking on private networks",
		Description: "Allows error tracking and analytics servers on private or loopback addresses, and plain http to those addresses only. Metadata and link-local addresses stay refused.",
	})
	duration := func(key, env, def, title, desc string, lo, hi time.Duration) {
		Register(Definition{
			Key: key, Category: CategoryObservability, Kind: KindDuration, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(lo, hi), Title: title, Description: desc,
		})
	}
	registerLimit(Definition{
		Key: KeyTrackingMaxAttempts, Category: CategoryObservability, Default: "10", Env: "APP_TRACKING_MAX_ATTEMPTS", Apply: ApplyLive,
		Title:       "Error tracking: tries per deploy",
		Description: "How often a deploy the server refuses is reported again before it is given up. From 1 to 100. An outage of the server spends no try.",
	}, 1, 100)
	registerLimit(Definition{
		Key: KeyTrackingPassLimit, Category: CategoryObservability, Default: "50", Env: "APP_TRACKING_PASS_LIMIT", Apply: ApplyLive,
		Title:       "Error tracking: deploys per pass",
		Description: "Most deploys reported to one connection in one sync pass. From 1 to 500. The rest wait for the next pass.",
	}, 1, 500)
	duration(KeyTrackingClaimLease, "APP_TRACKING_CLAIM_LEASE", "10m", "Error tracking claim lease",
		"How long one report of a deploy may take before another control plane tries it again, from 5m to 1h.", 5*time.Minute, time.Hour)
	duration(KeyTrackingCreateCooldown, "APP_TRACKING_CREATE_COOLDOWN", "30s", "Error tracking project cooldown",
		"How long an app waits before it may create another project on an error tracking or analytics server, from 1s to 1h.", time.Second, time.Hour)
	duration(KeyTrackingRetryBase, "APP_TRACKING_RETRY_BASE", "30s", "Error tracking first retry",
		"Wait after the first failed report or outage, doubled after each further one, from 1s to 1h.", time.Second, time.Hour)
	duration(KeyTrackingRetryMax, "APP_TRACKING_RETRY_MAX", "1h", "Error tracking longest retry",
		"Longest wait between two tries, from 1m to 24h.", time.Minute, 24*time.Hour)
	duration(KeyTrackingErrorWindow, "APP_TRACKING_ERROR_WINDOW", "24h", "New error window",
		"How long after a deploy its new errors are counted, from 5m to 168h.", 5*time.Minute, 168*time.Hour)
	duration(KeyTrackingRequestTimeout, "APP_TRACKING_REQUEST_TIMEOUT", "15s", "Error tracking request timeout",
		"How long one call to an error tracking or analytics server may take, from 1s to 1m.", time.Second, time.Minute)
	duration(KeyTrackingSyncInterval, "APP_TRACKING_SYNC_INTERVAL", "1m", "Error tracking sync interval",
		"How often finished deploys are reported and new errors are counted, from 15s to 1h.", 15*time.Second, time.Hour)
}
