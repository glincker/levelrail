package runtimesettings

import "time"

// Limits of dependency aware push filtering and delivery metrics.
const (
	KeyDepGraphTimeoutSeconds = "git.depgraph.timeout_seconds"
	KeyDepGraphMaxMembers     = "git.depgraph.max_members"
	KeyDepGraphMaxManifestKB  = "git.depgraph.max_manifest_kb"
	KeyPushDecisionKeep       = "git.push_decisions.keep"
	KeyDeliveryMaxWindow      = "delivery_metrics.max_window"
	KeyDeliveryScanLimit      = "delivery_metrics.scan_limit"
	KeyDeliveryMinSamples     = "delivery_metrics.min_samples"
)

// Bounds and default of KeyDeliveryMaxWindow.
const (
	DeliveryMaxWindowFloor   = 24 * time.Hour
	DeliveryMaxWindowCeil    = 5 * 365 * 24 * time.Hour
	DeliveryMaxWindowDefault = 365 * 24 * time.Hour
)

func init() {
	// ref: 9486a49b8f5d
	limit := func(key string, cat Category, env, def, title, desc string, lo, hi int) {
		registerLimit(Definition{Key: key, Category: cat, Default: def, Env: env, Apply: ApplyLive, Title: title, Description: desc}, lo, hi)
	}
	limit(KeyDepGraphTimeoutSeconds, CategoryDeploys, "APP_DEPGRAPH_TIMEOUT_SECONDS", "15", "Dependency filter: read timeout",
		"Seconds allowed to read the repository when judging a push, from 1 to 300. On timeout the push deploys. A change applies to the next push.", 1, 300)
	limit(KeyDepGraphMaxMembers, CategoryDeploys, "APP_DEPGRAPH_MAX_MEMBERS", "200", "Dependency filter: most packages",
		"Workspaces with more packages than this always deploy, from 1 to 10000. A change applies to the next push.", 1, 10000)
	limit(KeyDepGraphMaxManifestKB, CategoryDeploys, "APP_DEPGRAPH_MAX_MANIFEST_KB", "64", "Dependency filter: largest manifest",
		"Largest workspace manifest read, in KiB, from 1 to 4096. A larger one counts as unreadable. A change applies to the next push.", 1, 4096)
	limit(KeyPushDecisionKeep, CategoryDeploys, "APP_PUSH_DECISION_KEEP", "50", "Push decisions: kept per app",
		"Recorded push decisions kept for each app, from 1 to 1000. Older ones are removed when the next push is recorded.", 1, 1000)
	limit(KeyDeliveryScanLimit, CategoryObservability, "APP_DELIVERY_SCAN_LIMIT", "20000", "Delivery metrics: deploys read",
		"Most deploys one delivery metrics request reads, from 100 to 1000000. A change applies to the next request.", 100, 1000000)
	limit(KeyDeliveryMinSamples, CategoryObservability, "APP_DELIVERY_MIN_SAMPLES", "3", "Delivery metrics: fewest samples",
		"Fewest samples before a delivery metric is reported, from 1 to 1000. A change applies to the next request.", 1, 1000)
	Register(Definition{
		Key: KeyDeliveryMaxWindow, Category: CategoryObservability, Kind: KindDuration, Default: DeliveryMaxWindowDefault.String(), Env: "APP_DELIVERY_MAX_WINDOW", Apply: ApplyLive,
		CheckValue: durationRangeCheck(DeliveryMaxWindowFloor, DeliveryMaxWindowCeil),
		Title:      "Delivery metrics: longest window", Description: "Longest window a delivery metrics request may ask for, from 24h to 43800h. A change applies to the next request.",
	})
}
