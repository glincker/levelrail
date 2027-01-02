package recoveryproof

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Environment variables for the staleness thresholds, in whole hours. 0 turns a threshold off.
const (
	EnvMaxProofAgeHours = "APP_RECOVERY_PROOF_MAX_AGE_HOURS"
	EnvMaxDataAgeHours  = "APP_RECOVERY_PROOF_MAX_DATA_AGE_HOURS"
)

const defaultMaxAge = 168 * time.Hour

// Thresholds say when evidence is too old. Zero never goes stale.
type Thresholds struct {
	MaxProofAge time.Duration
	MaxDataAge  time.Duration
}

// DefaultThresholds matches the proven restore deploy rule's default window of one week.
func DefaultThresholds() Thresholds {
	// ref: a1e70dbd5841
	return Thresholds{MaxProofAge: defaultMaxAge, MaxDataAge: defaultMaxAge}
}

// ThresholdsFrom reads the thresholds through lookup, such as os.LookupEnv. A bad value is an error.
func ThresholdsFrom(lookup func(string) (string, bool)) (Thresholds, error) {
	th := DefaultThresholds()
	for _, f := range []struct {
		name string
		dst  *time.Duration
	}{{EnvMaxProofAgeHours, &th.MaxProofAge}, {EnvMaxDataAgeHours, &th.MaxDataAge}} {
		raw, ok := lookup(f.name)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		hours, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || hours < 0 || hours > 87600 {
			return DefaultThresholds(), fmt.Errorf("recoveryproof: %s must be whole hours from 0 to 87600, got %q", f.name, raw)
		}
		*f.dst = time.Duration(hours) * time.Hour
	}
	return th, nil
}
