package runtimesettings

import (
	"context"
	"fmt"
	"time"
)

// Instance wide session limits. A team session policy can only tighten them.
const (
	KeySessionsMaxLifetime  = "sessions.max_lifetime"
	KeySessionsIdleTimeout  = "sessions.idle_timeout"
	KeySessionsRememberDays = "sessions.remember_days"
	KeySessionsRememberIdle = "sessions.remember_idle"
	KeySessionsMaxPerUser   = "sessions.max_per_user"
	KeySessionsExpiryNotice = "sessions.expiry_notice"
)

// Bounds of the session limits. The floors leave time to sign in and undo a mistake, so no value locks an admin out.
const (
	SessionLifetimeFloor     = 15 * time.Minute
	SessionIdleFloor         = 5 * time.Minute
	SessionLimitCeiling      = 90 * 24 * time.Hour
	SessionNoticeFloor       = time.Minute
	SessionNoticeCeiling     = time.Hour
	SessionRememberDaysLimit = 90
	SessionPerUserLimit      = 1000
)

// SessionPolicyKeys lists every instance session limit, for the policy page and the host-side reset.
func SessionPolicyKeys() []string {
	return []string{KeySessionsMaxLifetime, KeySessionsIdleTimeout, KeySessionsRememberDays, KeySessionsRememberIdle, KeySessionsMaxPerUser, KeySessionsExpiryNotice}
}

// ValueChecked returns a canonical value and errors when the saved settings cannot be read or a
// FailClosed setting holds an invalid value, for a caller that must fail closed.
func (s *Service) ValueChecked(ctx context.Context, key string) (string, error) {
	d, ok := s.definition(key)
	if !ok {
		return "", ErrUnknownKey
	}
	r, err := s.resolve(ctx, d)
	if err != nil {
		return r.canonical, err
	}
	if r.invalid != "" {
		return "", fmt.Errorf("%s: %s; fix it or remove it", key, r.invalid)
	}
	return r.canonical, nil
}

// idleSeed keeps the older meaning of 0 in APP_AUTH_ENGINE_SESSION_IDLE_TIMEOUT: no idle limit.
func idleSeed(raw string) (string, error) {
	if d, err := time.ParseDuration(raw); err == nil && d == 0 {
		return SessionLimitCeiling.String(), nil
	}
	return clampedSeed(SessionIdleFloor)(raw)
}

// clampedSeed moves an environment value from before the limits had bounds to the nearest allowed one,
// since falling back to the default could make a short lifetime longer.
func clampedSeed(floor time.Duration) func(string) (string, error) {
	return func(raw string) (string, error) {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return raw, nil
		}
		return min(max(d, floor), SessionLimitCeiling).String(), nil
	}
}

func init() {
	Register(Definition{
		Key: KeySessionsMaxLifetime, Category: CategorySecurity, Kind: KindDuration, Default: "24h",
		Env: "APP_SESSION_TTL", EnvConvert: clampedSeed(SessionLifetimeFloor), Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		CheckValue:  durationRangeCheck(SessionLifetimeFloor, SessionLimitCeiling),
		Title:       "Session lifetime",
		Description: "Longest a dashboard session lasts after sign-in, however active, from 15m to 2160h (90 days). A shorter value also ends sessions that are already older. A longer value applies to new sign-ins. Team session policies can only tighten it. API tokens are not affected.",
	})
	Register(Definition{
		Key: KeySessionsIdleTimeout, Category: CategorySecurity, Kind: KindDuration, Default: "8h",
		Env: "APP_AUTH_ENGINE_SESSION_IDLE_TIMEOUT", EnvConvert: idleSeed, Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		CheckValue:  durationRangeCheck(SessionIdleFloor, SessionLimitCeiling),
		Title:       "Session idle timeout",
		Description: "Sign a dashboard session out after this long without a request, from 5m to 2160h. 2160h means no idle limit. Team session policies can only tighten it.",
	})
	registerLimit(Definition{
		Key: KeySessionsRememberDays, Category: CategorySecurity, Default: "30", Env: "APP_SESSIONS_REMEMBER_DAYS",
		Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		Title:       "Remember this device",
		Description: "Days a session lasts when the person ticks Keep me signed in, from 0 to 90. 0 hides the choice. A remembered session uses sessions.remember_idle instead of the instance idle timeout, and team policies still apply.",
	}, 0, SessionRememberDaysLimit)
	Register(Definition{
		Key: KeySessionsRememberIdle, Category: CategorySecurity, Kind: KindDuration, Default: "168h",
		Env: "APP_SESSIONS_REMEMBER_IDLE", EnvConvert: idleSeed, Apply: ApplyLive, Risk: RiskWeakensSecurity, HigherIsWeaker: true,
		CheckValue:  durationRangeCheck(SessionIdleFloor, SessionLimitCeiling),
		Title:       "Idle timeout when kept signed in",
		Description: "Sign a kept session out after this long without a request, from 5m to 2160h. 2160h means no idle limit. Team session policies can only tighten it.",
	})
	registerLimit(Definition{
		Key: KeySessionsMaxPerUser, Category: CategorySecurity, Default: "0", Env: "APP_SESSIONS_MAX_PER_USER", Apply: ApplyLive,
		Title:       "Sessions per person",
		Description: "Most dashboard sessions one person can hold at once, from 0 to 1000. Over the limit the oldest session is signed out. 0 means no limit.",
	}, 0, SessionPerUserLimit)
	Register(Definition{
		Key: KeySessionsExpiryNotice, Category: CategorySecurity, Kind: KindDuration, Default: "5m",
		Env: "APP_SESSIONS_EXPIRY_NOTICE", Apply: ApplyLive, CheckValue: durationRangeCheck(SessionNoticeFloor, SessionNoticeCeiling),
		Title:       "Sign-out warning",
		Description: "How long before a session ends the dashboard shows a warning with a Stay signed in button, from 1m to 1h.",
	})
}
