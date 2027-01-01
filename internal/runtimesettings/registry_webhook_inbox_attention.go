package runtimesettings

// KeyWebhookInboxExpiryWarn is how long before the drop a waiting webhook is listed under needs attention.
const KeyWebhookInboxExpiryWarn = "webhook_inbox.expiry_warn"

func init() {
	// ref: d78b687ef0b4
	Register(Definition{
		Key: KeyWebhookInboxExpiryWarn, Category: CategoryDeploys, Kind: KindDuration, Default: "48h",
		Env: "APP_WEBHOOK_INBOX_EXPIRY_WARN", Apply: ApplyLive,
		Title:       "Webhook inbox drop warning",
		Description: "An app is listed under needs attention when its oldest waiting webhook is dropped within this time. 0 turns it off.",
	})
}
