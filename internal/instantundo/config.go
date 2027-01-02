// Package instantundo decides whether the previous release may be kept frozen
// and thawed on rollback. It is pure: callers pass facts in and act on the answer.
package instantundo

import (
	"strconv"
	"time"
)

// Environment names read by ConfigFromEnv.
const (
	EnvEnabled             = "APP_INSTANT_UNDO_ENABLED"
	EnvWindow              = "APP_INSTANT_UNDO_WINDOW"
	EnvMinAvailableBytes   = "APP_INSTANT_UNDO_MIN_AVAILABLE_BYTES"
	EnvMinAvailablePercent = "APP_INSTANT_UNDO_MIN_AVAILABLE_PERCENT"
	EnvSwapReserveBytes    = "APP_INSTANT_UNDO_SWAP_RESERVE_BYTES"
)

// Defaults used when a knob is unset or invalid.
const (
	DefaultWindow              = time.Hour
	DefaultMinAvailableBytes   = int64(256 << 20)
	DefaultMinAvailablePercent = 10
	DefaultSwapReserveBytes    = int64(128 << 20)
)

// Config holds the thresholds. The zero value is off.
type Config struct {
	Enabled bool
	// Window is how long a release stays parked.
	Window time.Duration
	// The available memory floor is the larger of the byte and percent limits.
	MinAvailableBytes   int64
	MinAvailablePercent int
	// SwapReserveBytes is the swap left free after the parked release moves into it.
	SwapReserveBytes int64
}

// ConfigFromEnv reads the knobs. It stays off unless APP_INSTANT_UNDO_ENABLED is "on".
// A caller with saved settings passes a lookup that consults them before the environment.
func ConfigFromEnv(lookup func(string) (string, bool)) Config {
	// ref: d24ac483cc2f
	get := func(k string) string { v, _ := lookup(k); return v }
	size := func(k string, def int64) int64 {
		if n, err := strconv.ParseInt(get(k), 10, 64); err == nil && n >= 0 {
			return n
		}
		return def
	}
	c := Config{
		Enabled:             get(EnvEnabled) == "on",
		Window:              DefaultWindow,
		MinAvailableBytes:   size(EnvMinAvailableBytes, DefaultMinAvailableBytes),
		MinAvailablePercent: DefaultMinAvailablePercent,
		SwapReserveBytes:    size(EnvSwapReserveBytes, DefaultSwapReserveBytes),
	}
	if d, err := time.ParseDuration(get(EnvWindow)); err == nil && d > 0 {
		c.Window = d
	}
	if p := size(EnvMinAvailablePercent, DefaultMinAvailablePercent); p <= 100 {
		c.MinAvailablePercent = int(p)
	}
	return c
}
