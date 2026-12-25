package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LoginLink is one one-time dashboard login link; only the token hash is stored.
type LoginLink struct {
	ID        string
	TokenHash string
	UserID    string
	MintedBy  string
	// MintedOnHost marks a link made on the server host, not by a signed-in account.
	MintedOnHost bool
	HostOSUser   string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	UsedAt       *time.Time
	RevokedAt    *time.Time
	// MintSessionID is the browser session to end once the link has signed in; empty ends none.
	MintSessionID string
}

// ErrLoginLinkUnusable covers unknown, used, revoked and expired links alike.
var ErrLoginLinkUnusable = errors.New("store: login link unusable")

const loginLinkColumns = `id, token_hash, user_id, minted_by, created_at, expires_at, used_at, revoked_at, minted_on_host, host_os_user, mint_session_id`

func scanLoginLink(row interface{ Scan(...any) error }) (LoginLink, error) {
	// ref: 4369a219fe09
	var (
		l                 LoginLink
		created, expires  string
		usedAt, revokedAt sql.NullString
	)
	if err := row.Scan(&l.ID, &l.TokenHash, &l.UserID, &l.MintedBy, &created, &expires, &usedAt, &revokedAt, &l.MintedOnHost, &l.HostOSUser, &l.MintSessionID); err != nil {
		return LoginLink{}, err
	}
	var err error
	if l.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return LoginLink{}, fmt.Errorf("store: login link %q created_at: %w", l.ID, err)
	}
	if l.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
		return LoginLink{}, fmt.Errorf("store: login link %q expires_at: %w", l.ID, err)
	}
	if usedAt.Valid {
		t, perr := time.Parse(time.RFC3339Nano, usedAt.String)
		if perr != nil {
			return LoginLink{}, fmt.Errorf("store: login link %q used_at: %w", l.ID, perr)
		}
		l.UsedAt = &t
	}
	if revokedAt.Valid {
		t, perr := time.Parse(time.RFC3339Nano, revokedAt.String)
		if perr != nil {
			return LoginLink{}, fmt.Errorf("store: login link %q revoked_at: %w", l.ID, perr)
		}
		l.RevokedAt = &t
	}
	return l, nil
}

// CreateLoginLink inserts a new link.
func (db *DB) CreateLoginLink(ctx context.Context, l LoginLink) error {
	_, err := db.ExecContext(ctx, `INSERT INTO login_links (id, token_hash, user_id, minted_by, created_at, expires_at, minted_on_host, host_os_user, mint_session_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.TokenHash, l.UserID, l.MintedBy, formatTime(l.CreatedAt), formatTime(l.ExpiresAt), l.MintedOnHost, l.HostOSUser, l.MintSessionID)
	if err != nil {
		return fmt.Errorf("store: create login link %q: %w", l.ID, err)
	}
	return nil
}

// UsableLoginLink returns the live link for hash, without consuming it.
func (db *DB) UsableLoginLink(ctx context.Context, hash string, now time.Time) (LoginLink, error) {
	l, err := scanLoginLink(db.QueryRowContext(ctx, `SELECT `+loginLinkColumns+` FROM login_links WHERE token_hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return LoginLink{}, ErrLoginLinkUnusable
	}
	if err != nil {
		return LoginLink{}, fmt.Errorf("store: read login link: %w", err)
	}
	if l.UsedAt != nil || l.RevokedAt != nil || !now.Before(l.ExpiresAt) {
		return LoginLink{}, ErrLoginLinkUnusable
	}
	return l, nil
}

// ClaimLoginLink marks the link used; of concurrent callers exactly one succeeds.
func (db *DB) ClaimLoginLink(ctx context.Context, id string, now time.Time) error {
	// julianday, not text order: RFC3339Nano has a variable fraction width.
	res, err := db.ExecContext(ctx, `UPDATE login_links SET used_at = ? WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL AND julianday(expires_at) > julianday(?)`,
		formatTime(now), id, formatTime(now))
	return oneLoginLinkRow(res, err, "claim", id)
}

// RevokeLoginLink revokes one unused link.
func (db *DB) RevokeLoginLink(ctx context.Context, id string, now time.Time) error {
	res, err := db.ExecContext(ctx, `UPDATE login_links SET revoked_at = ? WHERE id = ? AND used_at IS NULL AND revoked_at IS NULL`, formatTime(now), id)
	return oneLoginLinkRow(res, err, "revoke", id)
}

func oneLoginLinkRow(res sql.Result, err error, op, id string) error {
	if err != nil {
		return fmt.Errorf("store: %s login link %q: %w", op, id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s login link %q: %w", op, id, err)
	}
	if n == 0 {
		return ErrLoginLinkUnusable
	}
	return nil
}

// OutstandingLoginLinks lists unused, unrevoked and unexpired links, newest first.
func (db *DB) OutstandingLoginLinks(ctx context.Context, now time.Time) ([]LoginLink, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+loginLinkColumns+` FROM login_links WHERE used_at IS NULL AND revoked_at IS NULL ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list login links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []LoginLink
	for rows.Next() {
		l, serr := scanLoginLink(rows)
		if serr != nil {
			return nil, fmt.Errorf("store: list login links: %w", serr)
		}
		if now.Before(l.ExpiresAt) {
			out = append(out, l)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list login links: %w", err)
	}
	return out, nil
}

// LoginLinkByID returns a link whatever its state.
func (db *DB) LoginLinkByID(ctx context.Context, id string) (LoginLink, error) {
	l, err := scanLoginLink(db.QueryRowContext(ctx, `SELECT `+loginLinkColumns+` FROM login_links WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return LoginLink{}, ErrLoginLinkUnusable
	}
	if err != nil {
		return LoginLink{}, fmt.Errorf("store: read login link %q: %w", id, err)
	}
	return l, nil
}

// RevokeLoginLinksForUser revokes links that sign in as, or were made by, userID; empty revokes all.
// A used link with no session yet is waiting on a second factor, so it is revoked too.
func (db *DB) RevokeLoginLinksForUser(ctx context.Context, userID string, now time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE login_links SET revoked_at = ? WHERE session_id = '' AND revoked_at IS NULL AND (? = '' OR user_id = ? OR minted_by = ?)`,
		formatTime(now), userID, userID, userID)
	if err != nil {
		return fmt.Errorf("store: revoke login links: %w", err)
	}
	return nil
}

// SetLoginLinkSession records which session a redeemed link created.
func (db *DB) SetLoginLinkSession(ctx context.Context, id, sessionID string) error {
	if _, err := db.ExecContext(ctx, `UPDATE login_links SET session_id = ? WHERE id = ?`, sessionID, id); err != nil {
		return fmt.Errorf("store: set login link session %q: %w", id, err)
	}
	return nil
}

// IsLoginLinkSession reports whether sessionID was created by a login link.
func (db *DB) IsLoginLinkSession(ctx context.Context, sessionID string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM login_links WHERE session_id = ? AND session_id != ''`, sessionID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: login link session lookup: %w", err)
	}
	return n > 0, nil
}
