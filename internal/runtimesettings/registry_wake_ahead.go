package runtimesettings

import (
	"fmt"
	"strconv"
	"time"
)

// Waking sleeping apps ahead of their expected use.
const (
	KeyWakeAheadEnabled  = "wake_ahead.enabled"
	KeyWakeAheadLead     = "wake_ahead.lead"
	KeyWakeAheadMinShare = "wake_ahead.min_share"
)

func init() {
	// ref: cee47cc691ea
	Register(Definition{
		Key: KeyWakeAheadEnabled, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_WAKE_AHEAD", Apply: ApplyLive,
		Title:       "Wake apps before they are usually used",
		Description: "On, an app that went to sleep because it was idle is woken shortly before a time it has been visited repeatedly. Apps stopped, suspended or put to sleep by a person or a schedule stay down. Early wakes nobody uses pause it for that app.",
	})
	Register(Definition{
		Key: KeyWakeAheadLead, Category: CategoryDeploys, Kind: KindDuration, Default: "2m",
		Env: "APP_WAKE_AHEAD_LEAD", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, time.Hour),
		Title:       "How early to wake an app",
		Description: "How long before the expected visit time the app is woken, from 1m to 1h.",
	})
	Register(Definition{
		Key: KeyWakeAheadMinShare, Category: CategoryDeploys, Kind: KindString, Default: "0.8",
		Env: "APP_WAKE_AHEAD_MIN_SHARE", Apply: ApplyLive, CheckValue: checkWakeAheadShare,
		Title:       "Confidence needed to wake early",
		Description: "Share of recorded days or weeks that must have had a visit at that time, above 0.5 and at most 1.",
	})
}

func checkWakeAheadShare(v string) error {
	if f, err := strconv.ParseFloat(v, 64); err != nil || f <= 0.5 || f > 1 {
		return fmt.Errorf("%q is not a number above 0.5 and at most 1", v)
	}
	return nil
}
