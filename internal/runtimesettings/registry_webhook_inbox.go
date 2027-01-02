package runtimesettings

// Webhook inbox: signed webhooks accepted and kept for an app.
const (
	KeyWebhookInboxEnabled            = "webhook_inbox.enabled"
	KeyWebhookInboxWakeEnabled        = "webhook_inbox.wake_enabled"
	KeyWebhookInboxMaxBodyBytes       = "webhook_inbox.max_body_bytes"
	KeyWebhookInboxMaxHeaderBytes     = "webhook_inbox.max_header_bytes"
	KeyWebhookInboxRatePerIP          = "webhook_inbox.rate_per_ip_per_minute"
	KeyWebhookInboxRatePerHook        = "webhook_inbox.rate_per_hook_per_minute"
	KeyWebhookInboxAppMaxPending      = "webhook_inbox.app_max_pending"
	KeyWebhookInboxAppMaxPendingBytes = "webhook_inbox.app_max_pending_bytes"
	KeyWebhookInboxGlobalMaxBytes     = "webhook_inbox.global_max_bytes"
	KeyWebhookInboxDeliveredRetention = "webhook_inbox.delivered_retention"
	KeyWebhookInboxPendingRetention   = "webhook_inbox.pending_retention"
	KeyWebhookInboxSignatureTolerance = "webhook_inbox.signature_tolerance"
	KeyWebhookInboxDeliveryTimeout    = "webhook_inbox.delivery_timeout"
)

func init() {
	// ref: 7c0fa49ad613
	Register(Definition{
		Key: KeyWebhookInboxEnabled, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_WEBHOOK_INBOX_ENABLED", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		Title:       "Webhook inbox",
		Description: "Accept signed webhooks at a public address per app and keep them until they are sent to the app. Off answers 404.",
	})
	Register(Definition{
		Key: KeyWebhookInboxWakeEnabled, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_WEBHOOK_INBOX_WAKE_ENABLED", Apply: ApplyLive,
		Title:       "Webhook inbox wakes sleeping apps",
		Description: "Let a replay wake a sleeping app. Off refuses the replay while the app sleeps.",
	})
	register := func(key, env, def string, lo, hi int, title, desc string) {
		Register(Definition{
			Key: key, Category: CategorySecurity, Kind: KindInt, Default: def,
			Env: env, Apply: ApplyLive, CheckValue: intRangeCheck(lo, hi), Title: title, Description: desc,
		})
	}
	register(KeyWebhookInboxMaxBodyBytes, "APP_WEBHOOK_INBOX_MAX_BODY_BYTES", "1048576", 1024, 16<<20,
		"Webhook inbox body limit", "Largest webhook body accepted, in bytes.")
	register(KeyWebhookInboxMaxHeaderBytes, "APP_WEBHOOK_INBOX_MAX_HEADER_BYTES", "32768", 1024, 1<<20,
		"Webhook inbox header limit", "Largest total request header size accepted, in bytes.")
	register(KeyWebhookInboxRatePerIP, "APP_WEBHOOK_INBOX_RATE_PER_IP", "120", 1, 100000,
		"Webhook inbox rate per address", "Requests per minute accepted from one client address.")
	register(KeyWebhookInboxRatePerHook, "APP_WEBHOOK_INBOX_RATE_PER_HOOK", "60", 1, 100000,
		"Webhook inbox rate per hook", "Requests per minute accepted by one hook.")
	register(KeyWebhookInboxAppMaxPending, "APP_WEBHOOK_INBOX_APP_MAX_PENDING", "1000", 1, 100000,
		"Waiting webhooks per app", "Undelivered webhooks kept for one app. More are refused, none are evicted.")
	register(KeyWebhookInboxAppMaxPendingBytes, "APP_WEBHOOK_INBOX_APP_MAX_PENDING_BYTES", "67108864", 1<<20, 1<<30,
		"Waiting webhook bytes per app", "Bytes of undelivered webhooks kept for one app. More are refused.")
	register(KeyWebhookInboxGlobalMaxBytes, "APP_WEBHOOK_INBOX_GLOBAL_MAX_BYTES", "536870912", 1<<20, 1<<31-1,
		"Webhook inbox total bytes", "Bytes of stored webhooks across all apps. More are refused.")
	duration := func(key, env, def, title, desc string) {
		Register(Definition{
			Key: key, Category: CategorySecurity, Kind: KindDuration, Default: def,
			Env: env, Apply: ApplyLive, Title: title, Description: desc,
		})
	}
	duration(KeyWebhookInboxDeliveredRetention, "APP_WEBHOOK_INBOX_DELIVERED_RETENTION", "72h",
		"Delivered webhook retention", "How long a delivered webhook is kept.")
	duration(KeyWebhookInboxPendingRetention, "APP_WEBHOOK_INBOX_PENDING_RETENTION", "336h",
		"Undelivered webhook retention", "How long a webhook that was never delivered is kept.")
	duration(KeyWebhookInboxSignatureTolerance, "APP_WEBHOOK_INBOX_SIGNATURE_TOLERANCE", "5m",
		"Webhook signature time window", "How far a signed timestamp may differ from the server clock.")
	duration(KeyWebhookInboxDeliveryTimeout, "APP_WEBHOOK_INBOX_DELIVERY_TIMEOUT", "30s",
		"Webhook replay timeout", "How long one replay may take, waking the app included.")
}
