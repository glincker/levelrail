package store

// Channel bounds that both internal/alerting and internal/iac check, kept here to avoid an import cycle.
const (
	// MaxMessageTemplateLen bounds a channel template so it fits chat message limits.
	MaxMessageTemplateLen = 2000
	// NotifyKindWebpush is the channel kind that needs no target URL.
	NotifyKindWebpush = "webpush"
)

// ref: c409d2ee7273
