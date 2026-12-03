package runtimesettings

import (
	"fmt"
	"time"
)

const (
	// KeyAuthMFAMaxFailures is the wrong second-factor codes per user before a lockout.
	KeyAuthMFAMaxFailures = "auth.mfa_max_failures"
	// KeyAuthMFALockout is how long that lockout lasts.
	KeyAuthMFALockout = "auth.mfa_lockout"

	minMFALockout = time.Minute
	maxMFALockout = 24 * time.Hour
)

func checkMFALockout(v string) error {
	// ref: 0abfe05c53b3
	d, err := time.ParseDuration(v)
	if err != nil || d < minMFALockout || d > maxMFALockout {
		return fmt.Errorf("must be a duration from %s to %s", minMFALockout, maxMFALockout)
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyAuthMFAMaxFailures, Category: CategorySecurity, Kind: KindInt, Default: "5",
		Env: "APP_AUTH_ENGINE_MFA_MAX_FAILURES", Apply: ApplyLive, CheckValue: intRangeCheck(3, 20),
		Title:       "Wrong two-factor codes before lockout",
		Description: "Wrong authenticator or recovery codes one account may enter, across all sign-ins and confirmations, before second-factor checks are refused. From 3 to 20. A correct code resets the count.",
	})
	Register(Definition{
		Key: KeyAuthMFALockout, Category: CategorySecurity, Kind: KindDuration, Default: "15m",
		Env: "APP_AUTH_ENGINE_MFA_LOCKOUT", Apply: ApplyLive, CheckValue: checkMFALockout,
		Title:       "Two-factor lockout length",
		Description: "How long second-factor checks stay refused after too many wrong codes, from 1m to 24h. Applies to lockouts that start after the change.",
	})
}
