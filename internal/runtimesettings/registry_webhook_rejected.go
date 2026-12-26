package runtimesettings

// KeyWebhookRejectedAttentionAfter is how many rejected deliveries in a row raise an attention item.
const KeyWebhookRejectedAttentionAfter = "webhooks.rejected_attention_after"

func init() {
	// ref: c4ce0c32223a
	registerLimitInt(KeyWebhookRejectedAttentionAfter, "APP_WEBHOOK_REJECTED_ATTENTION_AFTER", "2", "Rejected pushes before attention", "How many webhook deliveries in a row must fail the signature check before the app is listed under needs attention.", 1, 20)
}
