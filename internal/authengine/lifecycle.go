package authengine

import (
	"context"
	"database/sql"
	"fmt"
)

// DisableUser blocks every sign-in of a platform user and, in the same
// library call, revokes their sessions, API tokens and trusted devices.
func (e *Engine) DisableUser(ctx context.Context, legacyID string) error {
	engine, err := e.dir.EnsureEngineUser(ctx, legacyID)
	if err != nil {
		return err
	}
	id, err := parseULID(engine)
	if err != nil {
		return err
	}
	if err := e.auth.DisableUser(ctx, id); err != nil {
		return fmt.Errorf("authengine: disable user %s: %w", legacyID, err)
	}
	return nil
}

// EnableUser lifts DisableUser. Revoked sessions and tokens stay revoked.
func (e *Engine) EnableUser(ctx context.Context, legacyID string) error {
	engine, ok, err := e.dir.EngineUserID(ctx, legacyID)
	if err != nil || !ok {
		return err
	}
	id, err := parseULID(engine)
	if err != nil {
		return err
	}
	if err := e.auth.EnableUser(ctx, id); err != nil {
		return fmt.Errorf("authengine: enable user %s: %w", legacyID, err)
	}
	return nil
}

// SetMustChangePassword flags a platform user so every sign-in is refused
// until a password reset completes. Setting it revokes the user's sessions.
func (e *Engine) SetMustChangePassword(ctx context.Context, legacyID string, required bool) error {
	engine, err := e.dir.EnsureEngineUser(ctx, legacyID)
	if err != nil {
		return err
	}
	id, err := parseULID(engine)
	if err != nil {
		return err
	}
	if err := e.auth.SetMustChangePassword(ctx, id, required); err != nil {
		return fmt.Errorf("authengine: set must change password for %s: %w", legacyID, err)
	}
	return nil
}

// AccountState is a platform user's lifecycle flags.
type AccountState struct {
	Disabled           bool
	MustChangePassword bool
}

// AccountStates returns the flags of every platform user that has any set.
func (e *Engine) AccountStates(ctx context.Context) (map[string]AccountState, error) {
	rows, err := e.db.QueryContext(ctx, `
		SELECT m.legacy_id, s.disabled_at IS NOT NULL, s.must_change_password FROM theauth_account_states s
		JOIN authengine_user_map m ON m.engine_id = s.user_id`)
	if err != nil {
		return nil, fmt.Errorf("authengine: account states: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]AccountState{}
	for rows.Next() {
		var id string
		var st AccountState
		if err := rows.Scan(&id, &st.Disabled, &st.MustChangePassword); err != nil {
			return nil, fmt.Errorf("authengine: account states: %w", err)
		}
		out[id] = st
	}
	return out, rows.Err()
}

// UserDisabled reports whether a platform user is disabled.
func (e *Engine) UserDisabled(ctx context.Context, legacyID string) (bool, error) {
	disabled, _, err := accountGates(ctx, e.db, legacyID)
	return disabled, err
}

// SignInMethods counts how a user can sign in without the password.
type SignInMethods struct {
	Passkeys, Identities int
}

// CountSignInMethods needs only the database, so the host recovery command can use it. Linked OAuth
// accounts are kept on both sides, so each provider counts once.
func CountSignInMethods(ctx context.Context, db *sql.DB, legacyID string) (SignInMethods, error) {
	var m SignInMethods
	if err := db.QueryRowContext(ctx, `
		WITH lib AS (SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)
		SELECT (SELECT COUNT(*) FROM theauth_webauthn_credentials WHERE user_id IN lib),
			(SELECT COUNT(*) FROM (SELECT provider FROM user_oauth_identities WHERE user_id = ?
				UNION SELECT provider FROM theauth_oauth_accounts WHERE user_id IN lib))
			+ (SELECT COUNT(*) FROM theauth_saml_identities WHERE user_id IN lib)`,
		legacyID, legacyID).Scan(&m.Passkeys, &m.Identities); err != nil {
		return SignInMethods{}, fmt.Errorf("authengine: count sign-in methods: %w", err)
	}
	return m, nil
}

// SignInMethods is CountSignInMethods on the engine's database.
func (e *Engine) SignInMethods(ctx context.Context, legacyID string) (SignInMethods, error) {
	return CountSignInMethods(ctx, e.db, legacyID)
}

// RemoveSignInMethods deletes everything CountSignInMethods counts, or nothing.
func RemoveSignInMethods(ctx context.Context, db *sql.DB, legacyID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("authengine: remove sign-in methods: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	const lib = `(SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`
	for _, q := range []string{
		`DELETE FROM user_oauth_identities WHERE user_id = ?`,
		`DELETE FROM theauth_oauth_accounts WHERE user_id = ` + lib,
		`DELETE FROM theauth_saml_identities WHERE user_id = ` + lib,
		`DELETE FROM theauth_webauthn_credentials WHERE user_id = ` + lib,
	} {
		if _, err := tx.ExecContext(ctx, q, legacyID); err != nil {
			return fmt.Errorf("authengine: remove sign-in methods: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("authengine: remove sign-in methods: %w", err)
	}
	return nil
}

// accountGates reads what limits a user's sessions: the library's disabled
// state, through the id map, and a temporary password still to be replaced.
func accountGates(ctx context.Context, db *sql.DB, legacyID string) (disabled, passwordDue bool, err error) {
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM theauth_account_states s
				JOIN authengine_user_map m ON m.engine_id = s.user_id
				WHERE m.legacy_id = ? AND s.disabled_at IS NOT NULL),
			EXISTS (SELECT 1 FROM users WHERE id = ? AND password_change_due <> 0)`,
		legacyID, legacyID).Scan(&disabled, &passwordDue); err != nil {
		return false, false, fmt.Errorf("authengine: account state lookup: %w", err)
	}
	return disabled, passwordDue, nil
}
