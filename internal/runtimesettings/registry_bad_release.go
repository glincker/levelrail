package runtimesettings

import "time"

// Thresholds for finding the release an app got worse at, see docs/find-bad-release.md.
const (
	KeyBadReleaseCount                 = "bad_release.release_count"
	KeyBadReleaseMinWindow             = "bad_release.min_window"
	KeyBadReleaseSettle                = "bad_release.settle"
	KeyBadReleaseRatioPercent          = "bad_release.worse_ratio_percent"
	KeyBadReleaseMinEvents             = "bad_release.min_events"
	KeyBadReleaseMinDailyIncrease      = "bad_release.min_daily_increase"
	KeyBadReleaseMinRequests           = "bad_release.min_requests"
	KeyBadReleaseMinErrorPointIncrease = "bad_release.min_error_point_increase"
	KeyBadReleaseMinLatencyIncrease    = "bad_release.min_latency_increase"
)

func init() {
	// ref: 285bbce78081
	for _, d := range []Definition{
		{Key: KeyBadReleaseCount, Kind: KindInt, Default: "10", Env: "APP_BAD_RELEASE_COUNT",
			CheckValue: intRangeCheck(2, 50), Title: "Releases compared",
			Description: "How many of an app's newest releases are compared when looking for the one it got worse at."},
		{Key: KeyBadReleaseMinWindow, Kind: KindDuration, Default: "30m", Env: "APP_BAD_RELEASE_MIN_WINDOW",
			CheckValue: durationRangeCheck(time.Minute, 168*time.Hour), Title: "Shortest release window compared",
			Description: "A release live for less than this has too little data, unless it crash looped, ran out of memory or failed its watch."},
		{Key: KeyBadReleaseSettle, Kind: KindDuration, Default: "1m", Env: "APP_BAD_RELEASE_SETTLE",
			CheckValue: durationRangeCheck(0, time.Hour), Title: "Traffic ignored after a release",
			Description: "Request metrics this soon after a release goes live are ignored, as they can include the previous release."},
		{Key: KeyBadReleaseRatioPercent, Kind: KindInt, Default: "200", Env: "APP_BAD_RELEASE_WORSE_RATIO_PERCENT",
			CheckValue: intRangeCheck(101, 10000), Title: "How much worse counts",
			Description: "A rate or latency must reach this percent of the earlier releases to count as worse. 200 means twice."},
		{Key: KeyBadReleaseMinEvents, Kind: KindInt, Default: "3", Env: "APP_BAD_RELEASE_MIN_EVENTS",
			CheckValue: intRangeCheck(1, 10000), Title: "Fewest events that count",
			Description: "Restarts, new error groups or 5xx responses needed in a window before a rise counts."},
		{Key: KeyBadReleaseMinDailyIncrease, Kind: KindInt, Default: "2", Env: "APP_BAD_RELEASE_MIN_DAILY_INCREASE",
			CheckValue: intRangeCheck(0, 10000), Title: "Smallest rise in events per day",
			Description: "Restarts or new error groups must rise by at least this many per day to count."},
		{Key: KeyBadReleaseMinRequests, Kind: KindInt, Default: "100", Env: "APP_BAD_RELEASE_MIN_REQUESTS",
			CheckValue: intRangeCheck(1, 1000000), Title: "Fewest requests compared",
			Description: "A window with fewer requests has too little traffic to compare error rate or latency."},
		{Key: KeyBadReleaseMinErrorPointIncrease, Kind: KindInt, Default: "2", Env: "APP_BAD_RELEASE_MIN_ERROR_POINT_INCREASE",
			CheckValue: intRangeCheck(0, 100), Title: "Smallest rise in 5xx rate",
			Description: "The 5xx rate must rise by at least this many percentage points to count."},
		{Key: KeyBadReleaseMinLatencyIncrease, Kind: KindDuration, Default: "200ms", Env: "APP_BAD_RELEASE_MIN_LATENCY_INCREASE",
			CheckValue: durationRangeCheck(0, time.Minute), Title: "Smallest rise in p95 latency",
			Description: "The p95 latency must rise by at least this much to count."},
	} {
		d.Category, d.Apply = CategoryObservability, ApplyLive
		Register(d)
	}
}
