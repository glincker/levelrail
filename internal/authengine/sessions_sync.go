package authengine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	theauth "github.com/glincker/theauth-go/v2"
	"github.com/oklog/ulid/v2"

	"github.com/glincker/levelrail/internal/identity"
	"github.com/glincker/levelrail/internal/store"
)

func parseULID(s string) (theauth.ULID, error) {
	id, err := ulid.Parse(s)
	if err != nil {
		return theauth.ULID{}, fmt.Errorf("authengine: parse ulid: %w", err)
	}
	return id, nil
}

// LegacyUser is the slice of a platform user the library needs.
type LegacyUser struct {
	ID          string
	Email       string
	DisplayName string
	CreatedAt   time.Time
}

func normEmail(e string) string { return identity.NormalizeEmail(e) }

// SyncUser makes the library user for u exist and match: it creates the
// id-map row and library user when missing, and mirrors the password hash
// (bcrypt is accepted by the library and rehashed on the next login). An
// unmapped library user holding the same email is an orphan and is replaced.
func (s *Sessions) SyncUser(ctx context.Context, u LegacyUser) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("authengine: begin user sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var engineID string
	err = tx.QueryRowContext(ctx, `SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?`, u.ID).Scan(&engineID)
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		engineID = ulid.Make().String()
		if err := dropOrphan(ctx, tx, normEmail(u.Email)); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO authengine_user_map (legacy_id, engine_id) VALUES (?, ?)`, u.ID, engineID); err != nil {
			return "", fmt.Errorf("authengine: map user %s: %w", u.ID, err)
		}
	default:
		return "", fmt.Errorf("authengine: look up user map for %s: %w", u.ID, err)
	}

	created := u.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	now := time.Now().UTC().UnixMicro()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO theauth_users (id, email, name, display_name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET email = excluded.email, name = excluded.name,
			display_name = excluded.display_name, updated_at = excluded.updated_at`,
		engineID, normEmail(u.Email), u.DisplayName, u.DisplayName, created.UTC().UnixMicro(), now); err != nil {
		return "", fmt.Errorf("authengine: sync library user %s: %w", u.ID, err)
	}
	if err := mirrorPassword(ctx, tx, u.ID, engineID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("authengine: commit user sync: %w", err)
	}
	return engineID, nil
}

func dropOrphan(ctx context.Context, tx *sql.Tx, email string) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM theauth_users WHERE email = ?
		AND id NOT IN (SELECT engine_id FROM authengine_user_map)`, email); err != nil {
		return fmt.Errorf("authengine: drop orphan library user: %w", err)
	}
	return nil
}

// mirrorPassword copies the hash the platform holds right now. It is read inside the write: a hash the
// caller loaded earlier could bring back a password that was replaced meanwhile.
func mirrorPassword(ctx context.Context, tx *sql.Tx, legacyUserID, engineID string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO theauth_user_passwords (user_id, password_hash)
		SELECT ?, password_hash FROM users WHERE id = ? AND password_hash <> ''
		ON CONFLICT (user_id) DO UPDATE SET password_hash = excluded.password_hash`, engineID, legacyUserID); err != nil {
		return fmt.Errorf("authengine: mirror password hash: %w", err)
	}
	return nil
}

// SyncPassword makes the library password the platform's current one and
// reports the library id so the caller can audit the change.
func (s *Sessions) SyncPassword(ctx context.Context, legacyUserID string) (string, error) {
	engine, err := s.engineID(ctx, legacyUserID)
	if err != nil || engine == "" {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("authengine: begin password sync: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := mirrorPassword(ctx, tx, legacyUserID, engine); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM theauth_user_passwords WHERE user_id = ?
		AND NOT EXISTS (SELECT 1 FROM users WHERE id = ? AND password_hash <> '')`, engine, legacyUserID); err != nil {
		return "", fmt.Errorf("authengine: clear password hash: %w", err)
	}
	if err := clearMustChange(ctx, tx, engine); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("authengine: commit password sync: %w", err)
	}
	return engine, nil
}

// clearMustChange ends a forced change: a password set on the platform side satisfies it, as a library
// reset does.
func clearMustChange(ctx context.Context, tx *sql.Tx, engineID string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE theauth_account_states SET must_change_password = 0 WHERE user_id = ?`, engineID); err != nil {
		return fmt.Errorf("authengine: clear forced password change: %w", err)
	}
	return nil
}

// ReplacePassword sets a platform user's password on both sides in one transaction, so the old one can
// never stay live in the library while the platform says it is gone. See store.ReplaceUserPasswordIn for
// checked. It reports the library id, "" for a user the library does not know yet.
func (s *Sessions) ReplacePassword(ctx context.Context, legacyUserID string, checked *string, hash string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("authengine: begin password change: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := store.ReplaceUserPasswordIn(ctx, tx, legacyUserID, checked, hash); err != nil {
		return "", err
	}
	var engine string
	err = tx.QueryRowContext(ctx, `SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?`, legacyUserID).Scan(&engine)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("authengine: look up user map for %s: %w", legacyUserID, err)
	}
	if engine != "" {
		if err := mirrorPassword(ctx, tx, legacyUserID, engine); err != nil {
			return "", err
		}
		if err := clearMustChange(ctx, tx, engine); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("authengine: commit password change: %w", err)
	}
	return engine, nil
}

// DeleteUser removes a user's library side through the library's own account
// deletion, which cascades over sessions, tokens, passkeys, TOTP, linked
// identities, memberships and lifecycle state in one transaction. Call it
// after the platform user is deleted: the id-map cascade has already made
// every library session of that user unresolvable.
func (s *Sessions) DeleteUser(ctx context.Context, engineID string) error {
	if engineID == "" {
		return nil
	}
	id, err := parseULID(engineID)
	if err != nil {
		return err
	}
	s.mu.RLock()
	a := s.auth
	s.mu.RUnlock()
	if a == nil {
		return errors.New("authengine: sessions engine not bound")
	}
	if err := a.DeleteUser(ctx, id); err != nil && !errors.Is(err, theauth.ErrStorageNotFound) {
		return fmt.Errorf("authengine: delete library user %s: %w", engineID, err)
	}
	return nil
}

// EngineIDFor returns the library id mapped to a platform user, or "".
func (s *Sessions) EngineIDFor(ctx context.Context, legacyUserID string) (string, error) {
	return s.engineID(ctx, legacyUserID)
}

// LinkUser maps a platform user to an existing library user (first-run registration).
func (s *Sessions) LinkUser(ctx context.Context, legacyUserID, engineID string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO authengine_user_map (legacy_id, engine_id) VALUES (?, ?)`, legacyUserID, engineID); err != nil {
		return fmt.Errorf("authengine: link user %s: %w", legacyUserID, err)
	}
	return nil
}

// ensureSyncedByEmail creates the library user for a platform user that has
// none yet (created before the switch, or by a path that skipped the hook).
func (s *Sessions) ensureSyncedByEmail(ctx context.Context, email string) error {
	var u LegacyUser
	var created string
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.email, u.display_name, u.created_at FROM users u
		LEFT JOIN authengine_user_map m ON m.legacy_id = u.id
		WHERE lower(u.email) = lower(?) AND m.legacy_id IS NULL`, strings.TrimSpace(email)).Scan(&u.ID, &u.Email, &u.DisplayName, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("authengine: look up unsynced user: %w", err)
	}
	if t, perr := parseLegacyTime(created); perr == nil {
		u.CreatedAt = t
	}
	if _, err := s.SyncUser(ctx, u); err != nil {
		return err
	}
	return nil
}

func parseLegacyTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("authengine: parse timestamp: %w", err)
	}
	return t, nil
}
