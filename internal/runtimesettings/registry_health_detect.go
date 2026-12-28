package runtimesettings

import "time"

// KeyHealthDetectVerifyAfter is how long an applied health check gets before it is verified.
const KeyHealthDetectVerifyAfter = "apps.health_detect.verify_after"

func init() {
	// ref: bec61f8218c4
	Register(Definition{
		Key: KeyHealthDetectVerifyAfter, Category: CategoryNetworking, Kind: KindDuration, Default: "90s",
		Env: "APP_HEALTH_DETECT_VERIFY_AFTER", Apply: ApplyLive, CheckValue: durationRangeCheck(10*time.Second, 10*time.Minute),
		Title: "Health check: verify after", Description: "A one click health check is removed again if it fails this long after the restart.",
	})
}
