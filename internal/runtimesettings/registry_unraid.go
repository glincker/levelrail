package runtimesettings

import "time"

// KeyUnraidTimeout bounds one Unraid query. The API key lives in secret storage.
const KeyUnraidTimeout = "unraid.timeout"

func init() {
	// ref: b40f8a8bb459
	Register(Definition{Key: KeyUnraidTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "15s", Apply: ApplyLive,
		Env: "APP_UNRAID_TIMEOUT", CheckValue: durationRangeCheck(2*time.Second, time.Minute),
		Title: "Unraid timeout", Description: "How long one Unraid query may take, from 2s to 1m."})
}
