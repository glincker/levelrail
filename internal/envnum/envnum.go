// Package envnum parses numeric and duration settings with a fallback default.
// Callers pass the raw value, so each keeps its own lookup and trimming.
package envnum

import (
	"strconv"
	"time"
)

// Int returns v as an int, or def when v is not one.
func Int(v string, def int) int {
	// ref: dc855fdf5a1d
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return def
}

// IntPos is Int that also returns def for zero and negative values.
func IntPos(v string, def int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return def
}

// Int32 is Int that also returns def outside the 32-bit range.
func Int32(v string, def int) int {
	if n, err := strconv.ParseInt(v, 10, 32); err == nil {
		return int(n)
	}
	return def
}

// Int64 returns v as an int64, or def when v is not one.
func Int64(v string, def int64) int64 {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	return def
}

// Int64Pos is Int64 that also returns def for zero and negative values.
func Int64Pos(v string, def int64) int64 {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
		return n
	}
	return def
}

// Float returns v as a float64, or def when v is not one.
func Float(v string, def float64) float64 {
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f
	}
	return def
}

// FloatPos is Float that also returns def for NaN, zero and negative values.
func FloatPos(v string, def float64) float64 {
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
		return f
	}
	return def
}

// FloatNonNeg is Float that also returns def for NaN and negative values.
func FloatNonNeg(v string, def float64) float64 {
	if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
		return f
	}
	return def
}

// Duration returns v as a duration, or def when v is not one.
func Duration(v string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	return def
}

// DurationPos is Duration that also returns def for zero and negative values.
func DurationPos(v string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return def
}

// DurationNonNeg is Duration that also returns def for negative values.
func DurationNonNeg(v string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(v); err == nil && d >= 0 {
		return d
	}
	return def
}
