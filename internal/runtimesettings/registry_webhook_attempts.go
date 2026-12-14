package runtimesettings

// KeyWebhookAttemptLogKeep caps the per-target outbound webhook attempt log.
const (
	KeyWebhookAttemptLogKeep = "webhook_deliveries.log_keep"
	WebhookAttemptLogKeepDef = 100
)

func init() {
	// ref: 2654cda133e0
	registerLimit(Definition{
		Key: KeyWebhookAttemptLogKeep, Category: CategoryObservability, Default: "100", Env: "APP_WEBHOOK_ATTEMPT_LOG_KEEP", Apply: ApplyLive,
		Title:       "Webhook attempt log size",
		Description: "Delivery attempts kept per outbound webhook target, newest first. From 10 to 5000.",
	}, 10, 5000)
}
