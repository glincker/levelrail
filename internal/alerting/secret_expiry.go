package alerting

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

const secretExpiryDay = 24 * time.Hour

// secretExpiryInnerTiers are the closer reminders after the first warning.
var secretExpiryInnerTiers = []int{7, 1}

// ExpiringSecret is one app secret with an expiry date. WarnedDays is the
// smallest tier already alerted, nil when none was. Never a value.
type ExpiringSecret struct {
	App        string
	Key        string
	ExpiresAt  time.Time
	WarnedDays *int
}

// SecretExpirySource lists secrets inside the warning window and records alerted tiers.
type SecretExpirySource interface {
	// ExpiringSecrets returns secrets expiring within warnDays (expired ones too).
	ExpiringSecrets(ctx context.Context, now time.Time) (rows []ExpiringSecret, warnDays int, err error)
	MarkSecretExpiryWarned(ctx context.Context, app, key string, days int) error
}

// secretExpiryTier returns the smallest tier (warnDays, 7, 1, then 0 for expired)
// the secret has reached, so each tier alerts once.
func secretExpiryTier(left time.Duration, warnDays int) int {
	// ref: 685f773847d0
	if left <= 0 {
		return 0
	}
	tier := warnDays
	for _, t := range secretExpiryInnerTiers {
		if t < warnDays && left <= time.Duration(t)*secretExpiryDay {
			tier = t
		}
	}
	return tier
}

// EvaluateSecretExpiring runs one KindSecretExpiring rule. It fires when a
// secret reaches a new tier and resolves on the next pass with nothing new.
func EvaluateSecretExpiring(ctx context.Context, source SecretExpirySource, r Rule, now time.Time) (Rule, string, error) {
	rows, warnDays, err := source.ExpiringSecrets(ctx, now)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: %w", r.ID, err)
	}
	var lines []string
	for _, s := range rows {
		left := s.ExpiresAt.Sub(now)
		tier := secretExpiryTier(left, warnDays)
		if s.WarnedDays != nil && *s.WarnedDays <= tier {
			continue
		}
		if err := source.MarkSecretExpiryWarned(ctx, s.App, s.Key, tier); err != nil {
			return r, "", fmt.Errorf("alerting: evaluate rule %q: %w", r.ID, err)
		}
		when := fmt.Sprintf("expires %s (%d days)", s.ExpiresAt.UTC().Format(time.DateOnly), int(left/secretExpiryDay))
		if tier == 0 {
			when = "expired " + s.ExpiresAt.UTC().Format(time.DateOnly)
		}
		lines = append(lines, fmt.Sprintf("%s/%s %s", s.App, s.Key, when))
	}
	sort.Strings(lines)
	next := r
	next.LastEvaluatedAt = &now
	v := float64(len(lines))
	next.LastValue = &v
	var notice string
	if len(lines) > 0 {
		notice = "App secrets near expiry, rotate before they stop working: " + strings.Join(lines, "; ")
	}
	return advanceState(next, r, len(lines) > 0, 0, now), notice, nil
}
