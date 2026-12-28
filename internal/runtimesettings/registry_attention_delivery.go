package runtimesettings

import "errors"

// Keys of server warning delivery and history.
const (
	KeyAttentionNotifyEnabled  = "attention.notify_enabled"
	KeyAttentionNotifyMinimum  = "attention.notify_min_severity"
	KeyAttentionNotifyChannels = "attention.notify_channels"
	KeyAttentionNotifyPush     = "attention.notify_push"
	KeyAttentionClearHold      = "attention.clear_hold_minutes"
	KeyAttentionHourlyCap      = "attention.notify_hourly_cap"
	KeyAttentionRetryMax       = "attention.notify_retry_max_minutes"
	KeyAttentionSampleSeconds  = "attention.sample_seconds"
	KeyAttentionHistoryDays    = "attention.history_days"
)

var errAttentionSeverity = errors.New("value must be critical, warning or info")

func attentionSeverityCheck(v string) error {
	// ref: 676ac921ed27
	switch v {
	case "critical", "warning", "info":
		return nil
	}
	return errAttentionSeverity
}

func init() {
	Register(Definition{
		Key: KeyAttentionNotifyEnabled, Category: CategoryObservability, Kind: KindBool, Default: "true",
		Env: "APP_ATTENTION_NOTIFY_ENABLED", Apply: ApplyLive,
		Title:       "Send server warnings",
		Description: "Send a message when a server warning opens and when it clears. History is recorded either way.",
	})
	Register(Definition{
		Key: KeyAttentionNotifyMinimum, Category: CategoryObservability, Kind: KindString, Default: "critical",
		Env: "APP_ATTENTION_NOTIFY_MIN_SEVERITY", Apply: ApplyLive, CheckValue: attentionSeverityCheck,
		Title:       "Server warning severity floor",
		Description: "Lowest severity that is sent: critical, warning or info.",
	})
	Register(Definition{
		Key: KeyAttentionNotifyChannels, Category: CategoryObservability, Kind: KindString, Default: "",
		Env: "APP_ATTENTION_NOTIFY_CHANNELS", Apply: ApplyLive,
		Title:       "Server warning channels",
		Description: "Comma separated ids of server wide notification channels. Project channels never receive server warnings.",
	})
	Register(Definition{
		Key: KeyAttentionNotifyPush, Category: CategoryObservability, Kind: KindBool, Default: "true",
		Env: "APP_ATTENTION_NOTIFY_PUSH", Apply: ApplyLive,
		Title:       "Push server warnings to admins",
		Description: "Send a browser push to admins who turned notifications on.",
	})
	registerLimit(Definition{
		Key: KeyAttentionClearHold, Category: CategoryObservability, Default: "10",
		Env: "APP_ATTENTION_CLEAR_HOLD_MINUTES", Apply: ApplyLive,
		Title:       "Server warning clear hold (minutes)",
		Description: "Minutes a warning must stay gone before it counts as cleared, so a flapping one sends once.",
	}, 0, 1440)
	registerLimit(Definition{
		Key: KeyAttentionHourlyCap, Category: CategoryObservability, Default: "10",
		Env: "APP_ATTENTION_NOTIFY_HOURLY_CAP", Apply: ApplyLive,
		Title:       "Server warning messages per hour",
		Description: "Messages sent in one hour at most. Further warnings are folded into one summary.",
	}, 1, 500)
	registerLimit(Definition{
		Key: KeyAttentionRetryMax, Category: CategoryObservability, Default: "60",
		Env: "APP_ATTENTION_NOTIFY_RETRY_MAX_MINUTES", Apply: ApplyLive,
		Title:       "Server warning retry ceiling (minutes)",
		Description: "Longest wait between retries of a message that no channel accepted.",
	}, 1, 1440)
	registerLimit(Definition{
		Key: KeyAttentionSampleSeconds, Category: CategoryObservability, Default: "60",
		Env: "APP_ATTENTION_SAMPLE_SECONDS", Apply: ApplyLive,
		Title:       "Server warning check interval (seconds)",
		Description: "How often warnings are read to open and clear history entries.",
	}, 15, 3600)
	registerLimit(Definition{
		Key: KeyAttentionHistoryDays, Category: CategoryObservability, Default: "90",
		Env: "APP_ATTENTION_HISTORY_DAYS", Apply: ApplyLive,
		Title:       "Server warning history (days)",
		Description: "Days a cleared warning stays in history.",
	}, 1, 3650)
}
