package runtimesettings

import "time"

// KeyAlertsNotifyRetryAfterMax caps the wait a rate limiting receiver can ask for.
const KeyAlertsNotifyRetryAfterMax = "alerts.notify_retry_after_max"

func init() {
	// ref: bebb8fae6e95
	Register(Definition{
		Key: KeyAlertsNotifyRetryAfterMax, Category: CategoryObservability, Kind: KindDuration, Default: "15s",
		Env: "APP_NOTIFY_RETRY_AFTER_MAX", Apply: ApplyLive, CheckValue: durationRangeCheck(0, 2*time.Minute),
		Title:       "Longest rate limit wait for a notification",
		Description: "When a chat or webhook receiver answers 429 with Retry-After, the longest wait before sending again. A longer request fails the send. Other alerts wait meanwhile.",
	})
}
