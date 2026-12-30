package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrNoPriorRole is returned when a time-boxed grant has no role to return to.
var ErrNoPriorRole = errors.New("store: the user has no current role to return to")

const roleGrantTime = "2006-01-02T15:04:05.000000000Z"

// RoleGrant is a role held until ExpiresAt, after which the user returns to PriorRoleID.
type RoleGrant struct {
	ID          string
	UserID      string
	RoleID      string
	PriorRoleID string
	GrantedBy   string
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// GrantTimedRole assigns roleID until expires. A user already on a grant keeps the
// original prior role, so chained grants cannot make a temporary role permanent.
func (db *DB) GrantTimedRole(ctx context.Context, userID, roleID, grantedBy string, expires, now time.Time) (RoleGrant, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RoleGrant{}, fmt.Errorf("store: grant role: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The first statement is a write, so the lock is held before the current role is read.
	if _, err := revertDueTx(ctx, tx, userID, now); err != nil {
		return RoleGrant{}, err
	}
	role, err := getRoleTx(ctx, tx, roleID)
	if err != nil {
		return RoleGrant{}, err
	}
	var cur sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT role_id FROM users WHERE id = ?`, userID).Scan(&cur); errors.Is(err, sql.ErrNoRows) {
		return RoleGrant{}, ErrUserNotFound
	} else if err != nil {
		return RoleGrant{}, fmt.Errorf("store: grant role: %w", err)
	}
	prior := cur.String
	var activePrior sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT prior_role_id FROM role_grants WHERE user_id = ? AND ended_at IS NULL`, userID).Scan(&activePrior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return RoleGrant{}, fmt.Errorf("store: grant role: %w", err)
	}
	if activePrior.Valid {
		prior = activePrior.String
	}
	if prior == "" {
		return RoleGrant{}, ErrNoPriorRole
	}
	stamp := now.UTC().Format(roleGrantTime)
	if err := endActiveGrantsTx(ctx, tx, userID, "superseded", now); err != nil {
		return RoleGrant{}, err
	}
	abilities, err := marshalAbilities(role.Abilities)
	if err != nil {
		return RoleGrant{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET role_id = ?, abilities = ? WHERE id = ?`, roleID, abilities, userID); err != nil {
		return RoleGrant{}, fmt.Errorf("store: grant role: %w", err)
	}
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return RoleGrant{}, fmt.Errorf("store: grant role id: %w", err)
	}
	g := RoleGrant{ID: "rg_" + hex.EncodeToString(raw), UserID: userID, RoleID: roleID, PriorRoleID: prior, GrantedBy: grantedBy, ExpiresAt: expires.UTC(), CreatedAt: now.UTC()}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO role_grants (id, user_id, role_id, prior_role_id, granted_by, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		g.ID, userID, roleID, prior, grantedBy, g.ExpiresAt.Format(roleGrantTime), stamp); err != nil {
		return RoleGrant{}, fmt.Errorf("store: grant role: %w", err)
	}
	return g, tx.Commit()
}

// RevertExpiredRoleGrants returns users whose grant is due to their prior role, in one transaction.
// An empty userID covers every user. It is called at authorization time, not only from a sweep.
func (db *DB) RevertExpiredRoleGrants(ctx context.Context, userID string, now time.Time) ([]RoleGrant, error) {
	// A read first keeps the common nothing-due request off the single write connection.
	var one int
	err := db.reader().QueryRowContext(ctx,
		`SELECT 1 FROM role_grants WHERE ended_at IS NULL AND expires_at <= ? AND (? = '' OR user_id = ?) LIMIT 1`,
		now.UTC().Format(roleGrantTime), userID, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: check due role grants: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: revert role grants: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	done, err := revertDueTx(ctx, tx, userID, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: revert role grants: %w", err)
	}
	return done, nil
}

// revertDueTx ends due grants and restores each user's prior role inside tx. Its first
// statement is a write, which takes the database write lock before anything is read.
func revertDueTx(ctx context.Context, tx *sql.Tx, userID string, now time.Time) ([]RoleGrant, error) {
	stamp := now.UTC().Format(roleGrantTime)
	rows, err := tx.QueryContext(ctx,
		`UPDATE role_grants SET ended_at = ?, end_reason = 'expired'
		 WHERE ended_at IS NULL AND expires_at <= ? AND (? = '' OR user_id = ?)
		 RETURNING id, user_id, role_id, prior_role_id, granted_by, expires_at, created_at`, stamp, stamp, userID, userID)
	if err != nil {
		return nil, fmt.Errorf("store: end due role grants: %w", err)
	}
	due, err := scanEndedGrants(rows)
	if err != nil {
		return nil, err
	}
	for _, g := range due {
		if _, err := tx.ExecContext(ctx,
			`UPDATE users SET role_id = ?, abilities = COALESCE((SELECT abilities FROM roles WHERE id = ?), '[]') WHERE id = ?`,
			g.PriorRoleID, g.PriorRoleID, g.UserID); err != nil {
			return nil, fmt.Errorf("store: revert role grant: %w", err)
		}
		if err := auditGrantEndTx(ctx, tx, g, RoleGrantActionExpired, "expired"); err != nil {
			return nil, err
		}
	}
	return due, nil
}

// RoleGrantActionExpired and the two below are the audit actions for a grant that ended.
const (
	RoleGrantActionExpired    = "role.grant_expired"
	RoleGrantActionSuperseded = "role.grant_superseded"
	RoleGrantActionReplaced   = "role.grant_replaced"
)

// endActiveGrantsTx ends a user's running grant with reason and audits it in tx, so the
// access change and its record commit together or not at all.
func endActiveGrantsTx(ctx context.Context, tx *sql.Tx, userID, reason string, now time.Time) error {
	rows, err := tx.QueryContext(ctx,
		`UPDATE role_grants SET ended_at = ?, end_reason = ? WHERE user_id = ? AND ended_at IS NULL
		 RETURNING id, user_id, role_id, prior_role_id, granted_by, expires_at, created_at`,
		now.UTC().Format(roleGrantTime), reason, userID)
	if err != nil {
		return fmt.Errorf("store: end role grants %q: %w", userID, err)
	}
	ended, err := scanEndedGrants(rows)
	if err != nil {
		return err
	}
	action := RoleGrantActionReplaced
	if reason == "superseded" {
		action = RoleGrantActionSuperseded
	}
	for _, g := range ended {
		if err := auditGrantEndTx(ctx, tx, g, action, reason); err != nil {
			return err
		}
	}
	return nil
}

func scanEndedGrants(rows *sql.Rows) ([]RoleGrant, error) {
	var due []RoleGrant
	for rows.Next() {
		var g RoleGrant
		var exp, created string
		if err := rows.Scan(&g.ID, &g.UserID, &g.RoleID, &g.PriorRoleID, &g.GrantedBy, &exp, &created); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: scan role grant: %w", err)
		}
		g.ExpiresAt, _ = time.Parse(roleGrantTime, exp)
		g.CreatedAt, _ = time.Parse(roleGrantTime, created)
		due = append(due, g)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return due, nil
}

func auditGrantEndTx(ctx context.Context, tx *sql.Tx, g RoleGrant, action, reason string) error {
	id, err := NewAuditEntryID()
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"user_id": g.UserID, "role_id": g.RoleID, "returned_to": g.PriorRoleID, "granted_by": g.GrantedBy, "reason": reason})
	e := AuditEntry{
		ID: id, ActorType: "system", ActorID: "role-grant-expiry", ActorName: "system", Ability: "write",
		Method: "SYSTEM", Path: "role-grant-expiry", StatusCode: 200, CreatedAt: FormatAuditTime(time.Now()),
		ClientKind: "system", Action: action, Detail: string(raw),
	}
	if err := SaveAuditEntryTx(ctx, tx, e); err != nil {
		return fmt.Errorf("store: audit role grant end: %w", err)
	}
	return nil
}

// UserHasRoleGrants reports whether the user ever held a time-boxed grant, so callers know
// to clamp credentials that snapshot abilities.
func (db *DB) UserHasRoleGrants(ctx context.Context, userID string) (bool, error) {
	var n int
	if err := db.reader().QueryRowContext(ctx, `SELECT COUNT(1) FROM role_grants WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: role grants count: %w", err)
	}
	return n > 0, nil
}

func marshalAbilities(a []string) (string, error) {
	b, err := json.Marshal(nonNilSlice(a))
	if err != nil {
		return "", fmt.Errorf("store: marshal abilities: %w", err)
	}
	return string(b), nil
}

// ActiveRoleGrant returns the user's running temporary grant, if any.
func (db *DB) ActiveRoleGrant(ctx context.Context, userID string) (RoleGrant, bool, error) {
	var g RoleGrant
	var exp string
	err := db.QueryRowContext(ctx, `SELECT id, user_id, role_id, prior_role_id, granted_by, expires_at FROM role_grants WHERE user_id = ? AND ended_at IS NULL`, userID).
		Scan(&g.ID, &g.UserID, &g.RoleID, &g.PriorRoleID, &g.GrantedBy, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleGrant{}, false, nil
	}
	if err != nil {
		return RoleGrant{}, false, fmt.Errorf("store: active role grant: %w", err)
	}
	g.ExpiresAt, _ = time.Parse(roleGrantTime, exp)
	return g, true, nil
}
