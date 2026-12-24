package deploysafety

import (
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Bounds for the smoke overrides of one app, so a slow path cannot hold up
// the watch of every other app.
const (
	MinSmokeTimeout  = 100 * time.Millisecond
	MaxSmokeTimeout  = 30 * time.Second
	MaxSmokeAttempts = 20
)

// ResolveSmoke applies an app's smoke overrides over the platform defaults.
func ResolveSmoke(d Effective, s store.DeploySmokeSettings) (attempts int, timeout time.Duration) {
	attempts, timeout = d.SmokeAttempts, d.SmokeTimeout
	if s.Attempts != nil {
		attempts = *s.Attempts
	}
	if s.Timeout != nil {
		timeout = *s.Timeout
	}
	return attempts, timeout
}

// ValidateSmoke rejects settings the watcher cannot act on.
func ValidateSmoke(s store.DeploySmokeSettings) error {
	if s.OnFailure != store.SmokeOnFailureNotify && s.OnFailure != store.SmokeOnFailureRollback {
		return fmt.Errorf("on_failure must be %q or %q", store.SmokeOnFailureNotify, store.SmokeOnFailureRollback)
	}
	if s.Attempts != nil && (*s.Attempts < 1 || *s.Attempts > MaxSmokeAttempts) {
		return fmt.Errorf("attempts must be between 1 and %d", MaxSmokeAttempts)
	}
	if s.Timeout != nil && (*s.Timeout < MinSmokeTimeout || *s.Timeout > MaxSmokeTimeout) {
		return fmt.Errorf("timeout must be between %s and %s", MinSmokeTimeout, MaxSmokeTimeout)
	}
	if s.Enabled && len(s.Checks) == 0 {
		return errors.New("add at least one path before turning smoke checks on")
	}
	return nil
}
