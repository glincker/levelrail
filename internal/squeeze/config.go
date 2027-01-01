// Package squeeze plans which idle apps on one server may give memory back
// before the kernel starts killing, and measures the result. It never acts.
package squeeze

import (
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/hostpressure"
)

// Environment variables that tune the planner.
const (
	EnvEnabled      = "APP_SQUEEZE_ENABLED"
	EnvAct          = "APP_SQUEEZE_ACT"
	EnvPressure     = "APP_SQUEEZE_PRESSURE"
	EnvIdle         = "APP_SQUEEZE_IDLE"
	EnvTargetAvail  = "APP_SQUEEZE_TARGET_AVAILABLE_PERCENT"
	EnvMaxPerPass   = "APP_SQUEEZE_MAX_PER_PASS" //nolint:gosec // env var name, not a credential
	EnvMinBytes     = "APP_SQUEEZE_MIN_BYTES"
	EnvMaxSampleAge = "APP_SQUEEZE_MAX_SAMPLE_AGE"
	EnvCooldown     = "APP_SQUEEZE_WAKE_COOLDOWN"
)

// Defaults for the variables above.
const (
	DefaultIdle                     = 30 * time.Minute
	DefaultTargetAvailPercent       = 15.0
	DefaultMaxPerPass               = 1
	DefaultMinBytes           int64 = 64 << 20
	DefaultMaxSampleAge             = 2 * time.Minute
	DefaultCooldown                 = 15 * time.Minute
)

// Config holds the thresholds. The zero value is disabled.
type Config struct {
	Enabled bool
	// Act permits the caller to apply a plan; false means report only.
	Act bool
	// MinState is the host pressure at which planning starts.
	MinState hostpressure.State
	// Idle is how long an app must have had no activity.
	Idle time.Duration
	// TargetAvailPercent stops picking once this much memory is expected free.
	TargetAvailPercent float64
	MaxPerPass         int
	MinBytes           int64
	MaxSampleAge       time.Duration
	Cooldown           time.Duration
}

// ConfigFromEnv reads the Env* variables; planning and acting stay off unless set.
// Callers with live settings overwrite the returned fields, then call Normalized.
func ConfigFromEnv(getenv func(string) string) Config {
	// ref: 50624bc121b2
	if getenv == nil {
		getenv = os.Getenv
	}
	c := Config{MinState: hostpressure.State(getenv(EnvPressure))}
	c.Enabled, _ = strconv.ParseBool(getenv(EnvEnabled))
	c.Act, _ = strconv.ParseBool(getenv(EnvAct))
	c.Idle, _ = time.ParseDuration(getenv(EnvIdle))
	c.TargetAvailPercent, _ = strconv.ParseFloat(getenv(EnvTargetAvail), 64)
	c.MaxPerPass, _ = strconv.Atoi(getenv(EnvMaxPerPass))
	c.MinBytes, _ = strconv.ParseInt(getenv(EnvMinBytes), 10, 64)
	c.MaxSampleAge, _ = time.ParseDuration(getenv(EnvMaxSampleAge))
	c.Cooldown, _ = time.ParseDuration(getenv(EnvCooldown))
	return c.Normalized()
}

// Normalized replaces unset or invalid thresholds with the defaults.
func (c Config) Normalized() Config {
	if c.MinState != hostpressure.StateCritical {
		c.MinState = hostpressure.StateWarn
	}
	if c.Idle <= 0 {
		c.Idle = DefaultIdle
	}
	if !(c.TargetAvailPercent > 0 && c.TargetAvailPercent < 100) {
		c.TargetAvailPercent = DefaultTargetAvailPercent
	}
	if c.MaxPerPass <= 0 {
		c.MaxPerPass = DefaultMaxPerPass
	}
	if c.MinBytes <= 0 {
		c.MinBytes = DefaultMinBytes
	}
	if c.MaxSampleAge <= 0 {
		c.MaxSampleAge = DefaultMaxSampleAge
	}
	if c.Cooldown <= 0 {
		c.Cooldown = DefaultCooldown
	}
	return c
}
