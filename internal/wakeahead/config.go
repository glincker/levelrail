// Package wakeahead finds repeating visit times in an app's recorded history,
// says when to wake it early, and measures afterwards whether that paid off.
package wakeahead

import (
	"os"
	"strconv"
	"time"
)

// Environment variables that switch wake ahead on and tune it.
const (
	EnvEnabled       = "APP_WAKE_AHEAD"
	EnvTimezone      = "APP_WAKE_AHEAD_TIMEZONE"
	EnvWindow        = "APP_WAKE_AHEAD_WINDOW"
	EnvLead          = "APP_WAKE_AHEAD_LEAD"
	EnvDays          = "APP_WAKE_AHEAD_DAYS"
	EnvWeeks         = "APP_WAKE_AHEAD_WEEKS"
	EnvMinDays       = "APP_WAKE_AHEAD_MIN_DAYS"
	EnvMinWeeks      = "APP_WAKE_AHEAD_MIN_WEEKS"
	EnvMinShare      = "APP_WAKE_AHEAD_MIN_SHARE"
	EnvMaxMisses     = "APP_WAKE_AHEAD_MAX_MISSES"
	EnvMissCooldown  = "APP_WAKE_AHEAD_MISS_COOLDOWN"
	minPeriodsNeeded = 3
)

// Config holds the thresholds. The zero value is off.
type Config struct {
	Enabled bool
	// Location is the clock the pattern repeats on; nil means UTC.
	Location *time.Location
	// Window is how wide a recurring visit time may be.
	Window time.Duration
	// Lead is how long before the window the app is woken.
	Lead time.Duration
	// Days and Weeks are how far back daily and weekly repeats are counted.
	Days, Weeks int
	// MinDays and MinWeeks are the recorded periods needed before acting.
	MinDays, MinWeeks int
	// MinShare is the share of recorded periods that must have had a visit.
	MinShare float64
	// MaxMisses in a row pause early wakes for MissCooldown.
	MaxMisses    int
	MissCooldown time.Duration
}

// DefaultConfig is off, with thresholds that need most of the history to agree.
func DefaultConfig() Config {
	// ref: 98048a31839e
	return Config{
		Location: time.UTC, Window: 30 * time.Minute, Lead: 2 * time.Minute,
		Days: 14, Weeks: 6, MinDays: 7, MinWeeks: 4, MinShare: 0.8,
		MaxMisses: 3, MissCooldown: 7 * 24 * time.Hour,
	}
}

// ConfigFromEnv reads the Env* variables over DefaultConfig. A missing or
// malformed value keeps the default.
func ConfigFromEnv(getenv func(string) string) Config {
	if getenv == nil {
		getenv = os.Getenv
	}
	c := DefaultConfig()
	c.Enabled, _ = strconv.ParseBool(getenv(EnvEnabled))
	if name := getenv(EnvTimezone); name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			c.Location = loc
		}
	}
	duration := func(key string, into *time.Duration, lo, hi time.Duration) {
		if d, err := time.ParseDuration(getenv(key)); err == nil && d >= lo && d <= hi {
			*into = d
		}
	}
	count := func(key string, into *int, lo, hi int) {
		if n, err := strconv.Atoi(getenv(key)); err == nil && n >= lo && n <= hi {
			*into = n
		}
	}
	duration(EnvWindow, &c.Window, time.Minute, 4*time.Hour)
	duration(EnvLead, &c.Lead, 0, time.Hour)
	duration(EnvMissCooldown, &c.MissCooldown, time.Hour, 90*24*time.Hour)
	count(EnvDays, &c.Days, minPeriodsNeeded, 90)
	count(EnvWeeks, &c.Weeks, minPeriodsNeeded, 52)
	count(EnvMinDays, &c.MinDays, minPeriodsNeeded, 90)
	count(EnvMinWeeks, &c.MinWeeks, minPeriodsNeeded, 52)
	count(EnvMaxMisses, &c.MaxMisses, 1, 100)
	if f, err := strconv.ParseFloat(getenv(EnvMinShare), 64); err == nil && f > 0.5 && f <= 1 {
		c.MinShare = f
	}
	return c
}
