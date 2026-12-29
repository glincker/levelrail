package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/identity"
)

// User is a real, individually-identified account
// (migrations/0035_users.sql). PasswordHash is nil for an OAuth-only
// user. IsFirstUser marks the setup admin and bounds the first-login trust
// window; it grants nothing by itself. Second factors live in the auth
// library. Abilities (migrations/0045_user_abilities.sql)
// is the same shape and validation (internal/api's validateAbilities) as
// APIToken.Abilities: a session now carries real, checkable scoping
// instead of every session being treated as implicitly root.
type User struct {
	ID           string
	Email        string
	DisplayName  string
	PasswordHash *string
	Abilities    []string
	IsFirstUser  bool
	// FirstLoginTrustUsed, SetupSessionID and SetupIP back trust on first use (ClaimFirstLoginTrust).
	FirstLoginTrustUsed bool
	SetupSessionID      string
	SetupIP             string
	CreatedAt           time.Time
	LastLoginAt         *time.Time
	// PasswordChangeDue is set while the password is a temporary one issued on the server.
	PasswordChangeDue bool
	// TeamID and TeamRole pick the team a new user joins; empty means the
	// default team with a role matching Abilities.
	TeamID   string
	TeamRole string
}

// ErrUserNotFound is returned by GetUserByID and GetUserByEmail when no
// row matches.
var ErrUserNotFound = errors.New("store: user not found")

// ErrUserPasswordChanged means the password is no longer the one the caller checked.
var ErrUserPasswordChanged = errors.New("store: user password was changed meanwhile")

// ErrUserEmailExists is CreateUser's failure mode when email is already
// taken by a different row.
var ErrUserEmailExists = errors.New("store: user email already exists")

// ErrFirstUserExists is CreateUser's failure mode when u.IsFirstUser is
// true but a first user already exists (ux_users_single_first_user).
var ErrFirstUserExists = errors.New("store: first user already exists")

// CreateUser inserts a new user row, insert-only, never an upsert. On
// failure it re-checks by the relevant unique constraint to classify the
// cause, rather than assuming every failure means the same thing.
func (db *DB) CreateUser(ctx context.Context, u User) error {
	isFirst := 0
	if u.IsFirstUser {
		isFirst = 1
	}
	// Canonical form on write, and a case-insensitive pre-check so a legacy mixed-case row still blocks a duplicate.
	u.Email = identity.NormalizeEmail(u.Email)
	if _, getErr := db.GetUserByEmail(ctx, u.Email); getErr == nil {
		return ErrUserEmailExists
	}
	abilitiesJSON, err := json.Marshal(nonNilSlice(u.Abilities))
	if err != nil {
		return fmt.Errorf("store: marshal abilities for user %q: %w", u.ID, err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, email, display_name, password_hash, abilities, is_first_user, created_at, last_login_at, password_change_due)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, u.ID, u.Email, u.DisplayName, nullableString(u.PasswordHash), string(abilitiesJSON), isFirst, formatTime(u.CreatedAt), formatTimePtr(u.LastLoginAt), u.PasswordChangeDue)
	if err == nil {
		return db.joinInitialTeam(ctx, u)
	}

	if u.IsFirstUser {
		if _, getErr := db.getFirstUser(ctx); getErr == nil {
			return ErrFirstUserExists
		}
	}
	if _, getErr := db.GetUserByEmail(ctx, u.Email); getErr == nil {
		return ErrUserEmailExists
	}
	return fmt.Errorf("store: create user %q: %w", u.ID, err)
}

// userColumns is the shared SELECT column list every user-row reader
// below uses, so scanUser's argument order never drifts from what a
// given query actually asked for.
const userColumns = `id, email, display_name, password_hash, abilities, is_first_user, created_at, last_login_at, first_login_trust_used, setup_session_id, setup_ip, password_change_due`

// GetUserByID returns the user with this ID, or ErrUserNotFound.
func (db *DB) GetUserByID(ctx context.Context, id string) (*User, error) {
	row := db.reader().QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id)
	return scanUser(row.Scan)
}

// GetUserByEmail returns the user with this email, or ErrUserNotFound.
// The stored value isn't always a syntactically valid email: a
// pre-migration bare username migrates in unchanged (migrations/0035).
func (db *DB) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	row := db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE email = ?`, email)
	u, err := scanUser(row.Scan)
	if !errors.Is(err, ErrUserNotFound) {
		return u, err
	}
	// Legacy rows keep their original case; match them on the canonical form.
	row = db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE lower(email) = ? ORDER BY created_at LIMIT 1`, identity.NormalizeEmail(email))
	return scanUser(row.Scan)
}

func (db *DB) getFirstUser(ctx context.Context) (*User, error) {
	row := db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE is_first_user = 1`)
	return scanUser(row.Scan)
}

// ListUsers returns every user, oldest first.
func (db *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("store: list users: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []User
	for rows.Next() {
		u, err := scanUser(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan user row: %w", err)
		}
		out = append(out, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate user rows: %w", err)
	}
	return out, nil
}

// CountUsers returns how many user rows exist, BootstrapAdmin's "has
// anyone signed up yet" check.
func (db *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}
	return n, nil
}

// UpdateUserPasswordHash sets (or, given a nil hash, clears) a user's
// password and ends a pending forced change. Returns ErrUserNotFound if id doesn't exist.
func (db *DB) UpdateUserPasswordHash(ctx context.Context, id string, hash *string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, password_change_due = 0 WHERE id = ?
	`, nullableString(hash), id)
	if err != nil {
		return fmt.Errorf("store: update user %q password: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserNotFound, "update user %q password", id)
}

// ReplaceUserPassword is ReplaceUserPasswordIn outside a transaction.
func (db *DB) ReplaceUserPassword(ctx context.Context, id string, checked *string, hash string) error {
	return ReplaceUserPasswordIn(ctx, db, id, checked, hash)
}

// ReplaceUserPasswordIn sets a new password and ends a pending forced change, but only while the stored
// hash is still checked (nil means none). Anything else, a recovery on the server included, wins and the
// caller gets ErrUserPasswordChanged.
func ReplaceUserPasswordIn(ctx context.Context, ex execer, id string, checked *string, hash string) error {
	res, err := ex.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, password_change_due = 0 WHERE id = ? AND password_hash IS ?
	`, hash, id, nullableString(checked))
	if err != nil {
		return fmt.Errorf("store: replace user %q password: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserPasswordChanged, "replace user %q password", id)
}

// SetTemporaryPasswordHash sets a password the user must replace at the next
// sign-in, in one statement so the two can never disagree.
func (db *DB) SetTemporaryPasswordHash(ctx context.Context, id, hash string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, password_change_due = 1 WHERE id = ?
	`, hash, id)
	if err != nil {
		return fmt.Errorf("store: set temporary password for user %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserNotFound, "set temporary password for user %q", id)
}

// UpdateUserDisplayName sets a user's display name. Returns ErrUserNotFound
// if id doesn't exist.
func (db *DB) UpdateUserDisplayName(ctx context.Context, id, name string) error {
	res, err := db.ExecContext(ctx, `UPDATE users SET display_name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("store: update user %q display name: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserNotFound, "update user %q display name", id)
}

// UpdateUserAbilities replaces a user's Abilities wholesale, the same
// "fixed at mint time except this one field" shape api_tokens uses for
// LastUsedAt/RevokedAt. Validation (validateAbilities) is the caller's
// job (internal/api), not this layer's. It also clears the user's role, since
// hand-edited abilities no longer match any stored role. Returns
// ErrUserNotFound if id doesn't exist.
func (db *DB) UpdateUserAbilities(ctx context.Context, id string, abilities []string) error {
	abilitiesJSON, err := json.Marshal(nonNilSlice(abilities))
	if err != nil {
		return fmt.Errorf("store: marshal abilities for user %q: %w", id, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: update user %q abilities: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// A demotion must outlive a temporary grant, so the grant ends with it.
	now := time.Now()
	if _, err := revertDueTx(ctx, tx, id, now); err != nil {
		return err
	}
	if err := endActiveGrantsTx(ctx, tx, id, "replaced", now); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE users SET abilities = ?, role_id = NULL WHERE id = ?
	`, string(abilitiesJSON), id)
	if err != nil {
		return fmt.Errorf("store: update user %q abilities: %w", id, err)
	}
	if err := rowsAffectedOrNotFound(res, ErrUserNotFound, "update user %q abilities", id); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateUserLastLogin stamps last_login_at, called once per successful
// sign-in (password or OAuth). Returns ErrUserNotFound if id doesn't
// exist.
func (db *DB) UpdateUserLastLogin(ctx context.Context, id string, when time.Time) error {
	res, err := db.ExecContext(ctx, `
		UPDATE users SET last_login_at = ? WHERE id = ?
	`, formatTime(when), id)
	if err != nil {
		return fmt.Errorf("store: update user %q last login: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserNotFound, "update user %q last login", id)
}

// UserTOTPSecretsKey returns the internal/secrets serviceName a user's
// TOTP secret is stored under, parameterized by ID the same way
// BackupTargetSecretsKey(targetID) is: unlike GitHubAppSecretsKey's
// fixed singleton-row key, every user has their own. The "/" makes this
// structurally impossible to collide with a real desired_services name,
// same reasoning BackupTargetSecretsKey's own doc comment gives.
func UserTOTPSecretsKey(userID string) string {
	return "user-totp/" + userID
}

// DeleteUser removes a user row; the FK cascade (migrations/0035) takes
// any linked OAuth identities with it. Guards like "not the last user"
// live in internal/api/users.go, not here.
func (db *DB) DeleteUser(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete user %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrUserNotFound, "delete user %q", id)
}

func scanUser(scan func(dest ...any) error) (*User, error) {
	var (
		u             User
		passwordHash  sql.NullString
		abilitiesJSON string
		isFirst       int
		createdAt     string
		lastLoginNull sql.NullString
		trustUsed     int
	)
	if err := scan(&u.ID, &u.Email, &u.DisplayName, &passwordHash, &abilitiesJSON, &isFirst, &createdAt, &lastLoginNull, &trustUsed, &u.SetupSessionID, &u.SetupIP, &u.PasswordChangeDue); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	if passwordHash.Valid {
		u.PasswordHash = &passwordHash.String
	}
	if err := json.Unmarshal([]byte(abilitiesJSON), &u.Abilities); err != nil {
		return nil, fmt.Errorf("unmarshal abilities: %w", err)
	}
	u.IsFirstUser = isFirst != 0
	u.FirstLoginTrustUsed = trustUsed != 0
	parsedCreated, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse created_at: %w", err)
	}
	u.CreatedAt = parsedCreated
	u.LastLoginAt, err = parseTimePtr(lastLoginNull)
	if err != nil {
		return nil, fmt.Errorf("parse last_login_at: %w", err)
	}
	return &u, nil
}

// SetUserSetupSession records the session and address the setup admin registered from.
func (db *DB) SetUserSetupSession(ctx context.Context, userID, sessionID, ip string) error {
	if _, err := db.ExecContext(ctx, `UPDATE users SET setup_session_id = ?, setup_ip = ? WHERE id = ? AND is_first_user = 1`, sessionID, ip, userID); err != nil {
		return fmt.Errorf("store: set setup session for %q: %w", userID, err)
	}
	return nil
}

// ClaimFirstLoginTrust spends the one-time trust on first use and reports
// whether this call won it. The flag is never cleared, so a revoked trusted
// device cannot reopen it and concurrent logins cannot both win.
func (db *DB) ClaimFirstLoginTrust(ctx context.Context, userID string) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE users SET first_login_trust_used = 1 WHERE id = ? AND is_first_user = 1 AND first_login_trust_used = 0`, userID)
	if err != nil {
		return false, fmt.Errorf("store: claim first login trust for %q: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim first login trust for %q: rows: %w", userID, err)
	}
	return n == 1, nil
}

// rowsAffectedOrNotFound translates "zero rows changed" into notFound,
// the shared tail of a conditional single-row UPDATE/DELETE.
func rowsAffectedOrNotFound(res sql.Result, notFound error, msg string, id string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: "+msg+": rows affected: %w", id, err)
	}
	if n == 0 {
		return notFound
	}
	return nil
}
