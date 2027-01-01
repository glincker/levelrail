package squeeze

import (
	"os"
	"strconv"
	"time"
)

// Env variables for applying a memory limit from a report figure.
const (
	EnvMarginPercent = "APP_SQUEEZE_MARGIN_PERCENT"
	EnvMinData       = "APP_SQUEEZE_LIMIT_MIN_DATA"
	EnvOOMWindow     = "APP_SQUEEZE_LIMIT_OOM_WINDOW"
)

// Defaults and bounds of LimitPolicy.
const (
	DefaultMarginPercent = 25
	MaxMarginPercent     = 500
	DefaultMinData       = 24 * time.Hour
	DefaultOOMWindow     = 7 * 24 * time.Hour
	// MinLimitSamples is the fewest memory readings a limit may rest on.
	MinLimitSamples = 60

	limitStep = int64(1 << 20)
)

// LimitPolicy decides when a limit may be set from a report figure.
type LimitPolicy struct {
	MarginPercent int
	MinData       time.Duration
	OOMWindow     time.Duration
}

// LimitPolicyFromEnv reads the Env* variables, with defaults for unset or invalid values.
func LimitPolicyFromEnv(getenv func(string) string) LimitPolicy {
	// ref: 7d0914ac2aa5
	if getenv == nil {
		getenv = os.Getenv
	}
	p := LimitPolicy{MarginPercent: DefaultMarginPercent, MinData: DefaultMinData, OOMWindow: DefaultOOMWindow}
	if n, err := strconv.Atoi(getenv(EnvMarginPercent)); err == nil && n >= 0 && n <= MaxMarginPercent {
		p.MarginPercent = n
	}
	if d, err := time.ParseDuration(getenv(EnvMinData)); err == nil && d > 0 {
		p.MinData = d
	}
	if d, err := time.ParseDuration(getenv(EnvOOMWindow)); err == nil && d > 0 {
		p.OOMWindow = d
	}
	return p
}

// Limit is the report figure plus the margin, rounded up to a MiB and never under floor.
func (p LimitPolicy) Limit(memoryBytes, floor int64) int64 {
	v := memoryBytes + memoryBytes*int64(p.MarginPercent)/100
	return max((v+limitStep-1)/limitStep*limitStep, floor)
}
