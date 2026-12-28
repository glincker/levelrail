package runtimesettings

import "time"

// KeyTrueNASTimeout bounds one TrueNAS session. The API key lives in secret storage.
const KeyTrueNASTimeout = "truenas.timeout"

func init() {
	// ref: 0858db5869ef
	Register(Definition{Key: KeyTrueNASTimeout, Category: CategoryNetworking, Kind: KindDuration, Default: "20s", Apply: ApplyLive,
		Env: "APP_TRUENAS_TIMEOUT", CheckValue: durationRangeCheck(2*time.Second, 2*time.Minute),
		Title: "TrueNAS timeout", Description: "How long one TrueNAS session may take, from 2s to 2m."})
}
