package authengine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	sqlitestore "github.com/glincker/theauth-go/storage/sqlite"
	theauth "github.com/glincker/theauth-go/v2"
)

// MFAPolicy returns the live wrong-code budget and lockout length.
type MFAPolicy func(ctx context.Context) (maxFailures int, lockout time.Duration)

const (
	mfaThrottlePrefix       = "mfa:"
	defaultMFAThrottleReset = time.Hour
)

// mfaPolicyStore decides MFA lockouts at write time, because the library fixes
// its own threshold at construction. The library must run with MFAMaxFailures=1.
type mfaPolicyStore struct {
	*sqlitestore.ThrottleStore
	policy     MFAPolicy
	resetAfter time.Duration
}

func (s mfaPolicyStore) apply(ctx context.Context, key string, e theauth.LoginThrottleEntry) theauth.LoginThrottleEntry {
	// ref: db422f0eeec6
	if !strings.HasPrefix(key, mfaThrottlePrefix) || e.Failures == 0 {
		return e
	}
	maxFailures, lockout := s.policy(ctx)
	// An unusable policy falls back to the strict defaults, never to "no limit".
	if maxFailures <= 0 {
		maxFailures = defaultMFAMaxFailures
	}
	if lockout <= 0 {
		lockout = defaultMFALockout
	}
	e.BlockedUntil = time.Time{}
	e.ExpiresAt = e.LastFailure.Add(s.resetAfter)
	if e.Failures >= maxFailures {
		e.BlockedUntil = e.LastFailure.Add(lockout)
		e.ExpiresAt = e.BlockedUntil.Add(s.resetAfter)
	}
	return e
}

// Set stores the entry with the live lockout applied.
func (s mfaPolicyStore) Set(ctx context.Context, key string, e theauth.LoginThrottleEntry) error {
	return s.ThrottleStore.Set(ctx, key, s.apply(ctx, key, e))
}

// CompareAndSwap stores next with the live lockout applied.
func (s mfaPolicyStore) CompareAndSwap(ctx context.Context, key string, prev theauth.LoginThrottleEntry, prevExists bool, next theauth.LoginThrottleEntry) (bool, error) {
	return s.ThrottleStore.CompareAndSwap(ctx, key, prev, prevExists, s.apply(ctx, key, next))
}

func applyMFAPolicy(tcfg *theauth.Config, st *sqlitestore.Store, policy MFAPolicy) {
	if policy == nil || tcfg.LoginThrottle == nil {
		return
	}
	reset := tcfg.LoginThrottle.ResetAfter
	if reset <= 0 {
		reset = defaultMFAThrottleReset
	}
	tcfg.LoginThrottle.Store = mfaPolicyStore{ThrottleStore: st.ThrottleStore(), policy: policy, resetAfter: reset}
	tcfg.LoginThrottle.MFAMaxFailures = 1
}

// RemoveSecondFactor deletes a user's authenticator secret, recovery codes and
// code lockout. It needs no encryption key, so the host recovery command can use it.
func RemoveSecondFactor(ctx context.Context, db *sql.DB, legacyID string) error {
	m := &MFA{db: db}
	uid, err := m.EngineID(ctx, legacyID)
	if err != nil {
		return err
	}
	st, err := sqlitestore.New(db)
	if err != nil {
		return fmt.Errorf("authengine: mfa storage: %w", err)
	}
	return removeSecondFactor(ctx, st, uid)
}

// HasAuthenticator reports whether a user's sign-in asks for an authenticator
// code. Like RemoveSecondFactor it works on the host, without the engine.
func HasAuthenticator(ctx context.Context, db *sql.DB, legacyID string) (bool, error) {
	var on bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM theauth_totp_secrets t
			JOIN authengine_user_map m ON m.engine_id = t.user_id
			WHERE m.legacy_id = ? AND t.confirmed_at IS NOT NULL)`, legacyID).Scan(&on); err != nil {
		return false, fmt.Errorf("authengine: authenticator lookup: %w", err)
	}
	return on, nil
}

func removeSecondFactor(ctx context.Context, st *sqlitestore.Store, uid theauth.ULID) error {
	if err := st.DeleteTOTPSecret(ctx, uid); err != nil {
		return fmt.Errorf("authengine: delete totp secret: %w", err)
	}
	if err := st.ReplaceRecoveryCodes(ctx, uid, nil); err != nil {
		return fmt.Errorf("authengine: delete recovery codes: %w", err)
	}
	if err := st.ThrottleStore().Delete(ctx, mfaThrottlePrefix+uid.String()); err != nil {
		return fmt.Errorf("authengine: clear second factor lockout: %w", err)
	}
	return nil
}

// AdminReset removes another user's second factor. The caller authorizes and
// revokes sessions.
func (m *MFA) AdminReset(ctx context.Context, legacyID string) error {
	uid, err := m.EngineID(ctx, legacyID)
	if err != nil {
		return err
	}
	if err := removeSecondFactor(ctx, m.store, uid); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.enrollments, legacyID)
	m.mu.Unlock()
	m.auth.EmitAudit(ctx, "totp.admin_reset", theauth.TargetRef{Type: "user", ID: uid.String()}, nil)
	return nil
}

// AuthenticatorSince is when the user's authenticator was confirmed, zero when two-factor is off.
func AuthenticatorSince(ctx context.Context, db *sql.DB, legacyID string) (time.Time, error) {
	var at sql.NullInt64
	err := db.QueryRowContext(ctx, `
		SELECT t.confirmed_at FROM theauth_totp_secrets t
			JOIN authengine_user_map m ON m.engine_id = t.user_id
			WHERE m.legacy_id = ? AND t.confirmed_at IS NOT NULL`, legacyID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("authengine: authenticator date: %w", err)
	}
	return time.UnixMicro(at.Int64).UTC(), nil
}

// AuthenticatorSince is for a caller that has already proven the password.
func (s *Sessions) AuthenticatorSince(ctx context.Context, legacyID string) (time.Time, error) {
	return AuthenticatorSince(ctx, s.db, legacyID)
}
