package runtimesettings

// KeyWebhookAttemptLogKeep caps the per-target outbound webhook attempt log.
const (
	KeyWebhookAttemptLogKeep = "webhook_deliveries.log_keep"
	WebhookAttemptLogKeepDef = 100

	// KeyEventWebhookReplayCooldown is the minimum gap between two replays of one delivery.
	KeyEventWebhookReplayCooldown = "event_webhooks.replay_cooldown_seconds"
)

func init() {
	// ref: 2654cda133e0
	registerLimit(Definition{
		Key: KeyWebhookAttemptLogKeep, Category: CategoryObservability, Default: "100", Env: "APP_WEBHOOK_ATTEMPT_LOG_KEEP", Apply: ApplyLive,
		Title:       "Webhook attempt log size",
		Description: "Delivery attempts kept per outbound webhook target, newest first. From 10 to 5000.",
	}, 10, 5000)
	registerLimit(Definition{
		Key: KeyEventWebhookReplayCooldown, Category: CategoryObservability, Default: "60", Env: "APP_EVENT_WEBHOOK_REPLAY_COOLDOWN_SECONDS", Apply: ApplyLive,
		Title:       "Event webhook replay cooldown",
		Description: "Seconds before the same delivery can be replayed again. From 1 to 86400.",
	}, 1, 86400)
}
