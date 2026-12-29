package authengine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	theauth "github.com/glincker/theauth-go/v2"
	"github.com/glincker/theauth-go/v2/crypto"

	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/ids"
)

// ResolveOAuthUser returns the platform user id behind a library OAuth account
// and whether this call created the platform user. A user the library created
// on first sign-in gets a platform user holding newUserRoleID, and the identity
// is mirrored so rolling back keeps it.
func (e *Engine) ResolveOAuthUser(ctx context.Context, provider, providerUserID, newUserRoleID string) (string, bool, error) {
	rt := e.oauth
	if rt == nil {
		return "", false, errors.New("authengine: oauth is not enabled")
	}
	var engineID string
	err := rt.db.QueryRowContext(ctx, `
		SELECT user_id FROM theauth_oauth_accounts WHERE provider = ? AND provider_user_id = ?`,
		provider, providerUserID).Scan(&engineID)
	if err != nil {
		return "", false, fmt.Errorf("authengine: find oauth account: %w", err)
	}
	legacyID, created, err := rt.legacyUserFor(ctx, engineID, newUserRoleID)
	if err != nil {
		return "", false, err
	}
	identityID, err := randomID("oid_")
	if err != nil {
		return "", false, err
	}
	err = rt.wiring.Users.SaveOAuthIdentity(ctx, store.OAuthIdentity{
		ID: identityID, UserID: legacyID, Provider: provider, ProviderUserID: providerUserID, CreatedAt: time.Now(),
	})
	if err != nil && !errors.Is(err, store.ErrOAuthIdentityAlreadyLinked) {
		return "", false, fmt.Errorf("authengine: mirror oauth identity: %w", err)
	}
	return legacyID, created, nil
}

func (rt *oauthRuntime) legacyUserFor(ctx context.Context, engineID, roleID string) (string, bool, error) {
	var legacyID string
	err := rt.db.QueryRowContext(ctx, `SELECT legacy_id FROM authengine_user_map WHERE engine_id = ?`, engineID).Scan(&legacyID)
	if err == nil {
		return legacyID, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, fmt.Errorf("authengine: look up user map: %w", err)
	}
	var email, name, display sql.NullString
	err = rt.db.QueryRowContext(ctx, `SELECT email, name, display_name FROM theauth_users WHERE id = ?`, engineID).Scan(&email, &name, &display)
	if err != nil {
		return "", false, fmt.Errorf("authengine: load library user %s: %w", engineID, err)
	}
	addr := identity.NormalizeEmail(email.String)
	if addr == "" {
		return "", false, fmt.Errorf("authengine: library user %s has no email", engineID)
	}
	label := display.String
	if label == "" {
		label = name.String
	}
	if label == "" {
		label = addr
	}
	legacyID, err = randomID("user_")
	if err != nil {
		return "", false, err
	}
	if err := rt.wiring.Users.CreateProvisionedUser(ctx, store.User{
		ID: legacyID, Email: addr, DisplayName: label, CreatedAt: time.Now(),
	}, roleID); err != nil {
		return "", false, fmt.Errorf("authengine: create platform user for library user %s: %w", engineID, err)
	}
	if _, err := rt.db.ExecContext(ctx, `INSERT INTO authengine_user_map (legacy_id, engine_id) VALUES (?, ?)`, legacyID, engineID); err != nil {
		return "", false, fmt.Errorf("authengine: map user %s: %w", legacyID, err)
	}
	return legacyID, true, nil
}

func randomID(prefix string) (string, error) {
	s, err := ids.URL(9)
	if err != nil {
		return "", fmt.Errorf("authengine: generate %sid: %w", prefix, err)
	}
	return prefix + s, nil
}

// LinkOAuthIdentity mirrors an identity linked through the in-house link flow into the
// library, so a provider linked after cutover still signs in. Users not yet copied are
// skipped: the backfill carries their identities.
func (e *Engine) LinkOAuthIdentity(ctx context.Context, legacyUserID, provider, providerUserID string) error {
	rt := e.oauth
	if rt == nil {
		return nil
	}
	engineID, err := engineUserFor(ctx, rt.db, legacyUserID)
	if err != nil || engineID == "" {
		return err
	}
	return rt.insertOAuthAccount(ctx, rt.db, engineID, provider, providerUserID)
}

// LinkAccount records a linked identity in the platform and library tables in one
// transaction. An external account held by anyone else in either is refused with
// store.ErrOAuthIdentityAlreadyLinked.
func (e *Engine) LinkAccount(ctx context.Context, link store.OAuthIdentity) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("authengine: link account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	engineID, err := engineUserFor(ctx, tx, link.UserID)
	if err != nil {
		return err
	}
	var taken int
	if err := tx.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM user_oauth_identities
				WHERE provider = ? AND (provider_user_id = ? AND user_id <> ? OR user_id = ?))
			+ (SELECT COUNT(*) FROM theauth_oauth_accounts
				WHERE provider = ? AND provider_user_id = ? AND user_id <> ?)`,
		link.Provider, link.ProviderUserID, link.UserID, link.UserID,
		link.Provider, link.ProviderUserID, engineID).Scan(&taken); err != nil {
		return fmt.Errorf("authengine: check linked identity: %w", err)
	}
	if taken > 0 {
		return store.ErrOAuthIdentityAlreadyLinked
	}
	if err := store.InsertOAuthIdentity(ctx, tx, link); err != nil {
		return err
	}
	// With OAuth off (no key) the library table is never read for sign-in.
	if e.oauth != nil && engineID != "" {
		// A leftover row for another external account must not keep signing in.
		if _, err := tx.ExecContext(ctx, `DELETE FROM theauth_oauth_accounts WHERE user_id = ? AND provider = ?`, engineID, link.Provider); err != nil {
			return fmt.Errorf("authengine: replace linked identity: %w", err)
		}
		if err := e.oauth.insertOAuthAccount(ctx, tx, engineID, link.Provider, link.ProviderUserID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("authengine: link account: %w", err)
	}
	return nil
}

// TenantMatches applies the sign-in flow's Microsoft tenant rule to a linked account's token.
func TenantMatches(tenantID, accessToken string) bool {
	return strings.EqualFold(accessTokenTenant(&theauth.ProviderToken{AccessToken: accessToken}), tenantID)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// engineUserFor is "" for a user the backfill has not copied yet.
func engineUserFor(ctx context.Context, q rowQuerier, legacyUserID string) (string, error) {
	var engineID string
	err := q.QueryRowContext(ctx, `SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?`, legacyUserID).Scan(&engineID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("authengine: look up user map: %w", err)
	}
	return engineID, nil
}

type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (rt *oauthRuntime) insertOAuthAccount(ctx context.Context, ex sqlExecer, engineID, provider, providerUserID string) error {
	placeholder, err := crypto.Encrypt(rt.key, []byte{})
	if err != nil {
		return fmt.Errorf("authengine: encrypt oauth placeholder token: %w", err)
	}
	now := time.Now().UTC().UnixMicro()
	if _, err := ex.ExecContext(ctx, `
		INSERT INTO theauth_oauth_accounts (id, user_id, provider, provider_user_id, access_token_enc,
			refresh_token_enc, expires_at, scope, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, NULL, NULL, '', ?, ?)
		ON CONFLICT (provider, provider_user_id) DO NOTHING`,
		ulid.Make().String(), engineID, provider, providerUserID, placeholder, now, now); err != nil {
		return fmt.Errorf("authengine: mirror linked identity: %w", err)
	}
	return nil
}
