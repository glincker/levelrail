package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrGuestLinkNotFound is returned for a link that does not exist on that app.
var ErrGuestLinkNotFound = errors.New("store: guest link not found")

// ErrGuestLinkAppGone is returned when the app or preview was removed before the link was saved.
var ErrGuestLinkAppGone = errors.New("store: guest link app was removed")

// GuestLink invites someone to one signed-in app until it expires or is revoked.
type GuestLink struct {
	ID         string
	App        string
	Label      string
	TokenHash  string
	CreatedBy  string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	RevokedAt  time.Time
	LastUsedAt time.Time
}

// Live reports whether the link still admits anyone at now.
func (l GuestLink) Live(now time.Time) bool {
	// ref: 4d230104edab
	return l.RevokedAt.IsZero() && now.Before(l.ExpiresAt)
}

// GuestSession is a host-bound guest sign-in made from a link.
type GuestSession struct {
	TokenHash string
	LinkID    string
	Domain    string
	ExpiresAt time.Time
}

const guestLinkColumns = `l.id, l.app, l.label, l.created_by, l.created_at, l.expires_at, l.revoked_at, l.last_used_at`

func scanGuestLink(row interface{ Scan(...any) error }, extra ...any) (GuestLink, error) {
	var l GuestLink
	var created, expires, revoked, used string
	dest := append([]any{&l.ID, &l.App, &l.Label, &l.CreatedBy, &created, &expires, &revoked, &used}, extra...)
	if err := row.Scan(dest...); err != nil {
		return GuestLink{}, err
	}
	l.CreatedAt, l.ExpiresAt = parseGateTime(created), parseGateTime(expires)
	l.RevokedAt, l.LastUsedAt = parseGateTime(revoked), parseGateTime(used)
	return l, nil
}

// CreateGuestLink stores l while its app or preview exists: a link saved after the removal
// would come back to life with a new app of the same name.
func (db *DB) CreateGuestLink(ctx context.Context, l GuestLink) error {
	res, err := db.ExecContext(ctx, `INSERT INTO app_guest_links (id, app, label, token_hash, created_by, created_at, expires_at)
		SELECT ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM desired_services WHERE name = ?) OR EXISTS (SELECT 1 FROM preview_environments WHERE preview_app_id = ?)`,
		l.ID, l.App, l.Label, l.TokenHash, l.CreatedBy, gateTime(l.CreatedAt), gateTime(l.ExpiresAt), l.App, l.App)
	if err != nil {
		return fmt.Errorf("store: create guest link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: create guest link: %w", err)
	}
	if n == 0 {
		return ErrGuestLinkAppGone
	}
	return nil
}

// ListGuestLinks returns app's links, newest first.
func (db *DB) ListGuestLinks(ctx context.Context, app string) ([]GuestLink, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+guestLinkColumns+` FROM app_guest_links l WHERE l.app = ? ORDER BY l.created_at DESC`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list guest links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []GuestLink{}
	for rows.Next() {
		l, err := scanGuestLink(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan guest link: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetGuestLinkByToken looks a link up by its token hash.
func (db *DB) GetGuestLinkByToken(ctx context.Context, tokenHash string) (GuestLink, bool, error) {
	l, err := scanGuestLink(db.QueryRowContext(ctx, `SELECT `+guestLinkColumns+` FROM app_guest_links l WHERE l.token_hash = ?`, tokenHash))
	if errors.Is(err, sql.ErrNoRows) {
		return GuestLink{}, false, nil
	}
	if err != nil {
		return GuestLink{}, false, fmt.Errorf("store: get guest link: %w", err)
	}
	return l, true, nil
}

// RevokeGuestLink revokes one link of app and ends its sessions.
func (db *DB) RevokeGuestLink(ctx context.Context, app, id string, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: revoke guest link: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE app_guest_links SET revoked_at = CASE WHEN revoked_at = '' THEN ? ELSE revoked_at END WHERE id = ? AND app = ?`, gateTime(now), id, app)
	if err != nil {
		return fmt.Errorf("store: revoke guest link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: revoke guest link: %w", err)
	}
	if n == 0 {
		return ErrGuestLinkNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_guest_sessions WHERE link_id = ?`, id); err != nil {
		return fmt.Errorf("store: end guest sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit guest link revoke: %w", err)
	}
	return nil
}

// CreateGuestSession saves s only while its link is live and holds fewer than
// maxLive unexpired sessions, and marks the link used.
func (db *DB) CreateGuestSession(ctx context.Context, s GuestSession, now time.Time, maxLive int) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO app_guest_sessions (token_hash, link_id, domain, expires_at)
		SELECT ?, id, ?, ? FROM app_guest_links WHERE id = ? AND revoked_at = '' AND expires_at > ?
		AND (SELECT COUNT(*) FROM app_guest_sessions WHERE link_id = ? AND expires_at > ?) < ?`,
		s.TokenHash, s.Domain, gateTime(s.ExpiresAt), s.LinkID, gateTime(now), s.LinkID, gateTime(now), maxLive)
	if err != nil {
		return false, fmt.Errorf("store: create guest session: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE app_guest_links SET last_used_at = ? WHERE id = ?`, gateTime(now), s.LinkID); err != nil {
		return false, fmt.Errorf("store: mark guest link used: %w", err)
	}
	return true, nil
}

// GetGuestSession returns a session and the link it came from.
func (db *DB) GetGuestSession(ctx context.Context, tokenHash string) (GuestSession, GuestLink, bool, error) {
	s := GuestSession{TokenHash: tokenHash}
	var expires string
	l, err := scanGuestLink(db.QueryRowContext(ctx, `SELECT `+guestLinkColumns+`, s.link_id, s.domain, s.expires_at
		FROM app_guest_sessions s JOIN app_guest_links l ON l.id = s.link_id WHERE s.token_hash = ?`, tokenHash),
		&s.LinkID, &s.Domain, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return GuestSession{}, GuestLink{}, false, nil
	}
	if err != nil {
		return GuestSession{}, GuestLink{}, false, fmt.Errorf("store: get guest session: %w", err)
	}
	s.ExpiresAt = parseGateTime(expires)
	return s, l, true, nil
}

// PruneGuestData drops expired sessions, and links that ended before cutoff.
func (db *DB) PruneGuestData(ctx context.Context, now, cutoff time.Time) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_guest_sessions WHERE expires_at <= ?`, gateTime(now)); err != nil {
		return fmt.Errorf("store: prune guest sessions: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM app_guest_links WHERE expires_at < ? OR (revoked_at <> '' AND revoked_at < ?)`, gateTime(cutoff), gateTime(cutoff)); err != nil {
		return fmt.Errorf("store: prune guest links: %w", err)
	}
	return nil
}
