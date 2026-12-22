package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Errors the link store returns.
var (
	ErrLinkNotFound = errors.New("store: link not found")
	// ErrLinkState means the link is not in a state that allows the change.
	ErrLinkState = errors.New("store: link state does not allow this")
	// ErrLinkPairingExpired means the invitation ran out before both sides confirmed.
	ErrLinkPairingExpired = errors.New("store: link pairing expired")
	// ErrLinkPeerKeyUsed means the peer key already belongs to a current or past link.
	ErrLinkPeerKeyUsed = errors.New("store: link peer key was used before")
	// ErrLinkBlobConflict means another writer saved newer link state.
	ErrLinkBlobConflict = errors.New("store: link state was changed by another writer")
	// ErrLinkGrantTarget means a grant names a project or app that does not exist.
	ErrLinkGrantTarget = errors.New("store: link grant target not found")
	// ErrLinkWiden means the change would add access while only narrowing is allowed.
	ErrLinkWiden = errors.New("store: link access can only be reduced right now")
	// ErrLinkEmergencyLocked means the emergency lock blocks link changes.
	ErrLinkEmergencyLocked = errors.New("store: emergency lock blocks links")
)

// Link states. Revoked is final.
const (
	LinkPending   = "pending"
	LinkActive    = "active"
	LinkSuspended = "suspended"
	LinkRevoked   = "revoked"
)

// Link roles.
const (
	LinkRoleListen = "listen"
	LinkRoleDial   = "dial"
)

// Grant kinds and deploy modes.
const (
	LinkGrantStatus         = "status"
	LinkGrantDeployExisting = "deploy-existing"
	LinkModeAsk             = "ask"
	LinkModeAuto            = "auto"
)

// LinkReasonRestored is the state reason of links suspended by a restore.
const LinkReasonRestored = "restored"

// LinkStateKey is the secret key name of a link's encrypted state.
const LinkStateKey = "state"

// LinkSecretsKey is the internal/secrets serviceName holding a link's state. The prefix is one no app name can have.
func LinkSecretsKey(id string) string { return linkSecretsPrefix + id }

const linkSecretsPrefix = "_cp/link/"

// Link is one stored link to another control plane. It holds no key material.
type Link struct {
	ID               string
	Name             string
	Role             string
	Address          string
	State            string
	StateReason      string
	PeerName         string
	PeerKeyHash      string
	BlobVersion      int64
	PairExpiresAt    time.Time
	LocalConfirmedAt time.Time
	PeerConfirmedAt  time.Time
	CreatedBy        string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	LastSeenAt       time.Time
}

// LinkGrant is one thing the peer may do here.
type LinkGrant struct {
	Kind string
	// Target is a project id for status, an app name for deploy-existing.
	Target string
	// Mode is ask or auto for deploy-existing, empty otherwise.
	Mode        string
	GrantedBy   string
	GrantedAt   time.Time
	incarnation string
}

const linkColumns = `id, name, role, address, state, state_reason, peer_name, peer_key_hash, blob_version,
	pair_expires_at, local_confirmed_at, peer_confirmed_at, created_by, created_at, updated_at, last_seen_at`

func linkTime(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func scanLink(scan func(...any) error) (Link, error) {
	var l Link
	var expires, local, peer, created, updated, seen int64
	err := scan(&l.ID, &l.Name, &l.Role, &l.Address, &l.State, &l.StateReason, &l.PeerName, &l.PeerKeyHash, &l.BlobVersion,
		&expires, &local, &peer, &l.CreatedBy, &created, &updated, &seen)
	l.PairExpiresAt, l.LocalConfirmedAt, l.PeerConfirmedAt = linkTime(expires), linkTime(local), linkTime(peer)
	l.CreatedAt, l.UpdatedAt, l.LastSeenAt = linkTime(created), linkTime(updated), linkTime(seen)
	return l, err
}

type linkQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getLink(ctx context.Context, q linkQuerier, id string) (Link, error) {
	l, err := scanLink(q.QueryRowContext(ctx, `SELECT `+linkColumns+` FROM links WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrLinkNotFound
	}
	if err != nil {
		return Link{}, fmt.Errorf("store: get link: %w", err)
	}
	return l, nil
}

// GetLink returns one link.
func (db *DB) GetLink(ctx context.Context, id string) (Link, error) { return getLink(ctx, db, id) }

// ListLinks returns every link, revoked ones included, oldest first.
func (db *DB) ListLinks(ctx context.Context) ([]Link, error) { return db.queryLinks(ctx, "") }

func (db *DB) queryLinks(ctx context.Context, where string) ([]Link, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+linkColumns+` FROM links `+where+` ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Link{}
	for rows.Next() {
		l, err := scanLink(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan link: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list links: %w", err)
	}
	return out, nil
}

// ListLinkGrants returns the grants that still point at a live project or at the same life of an app.
func (db *DB) ListLinkGrants(ctx context.Context, id string) ([]LinkGrant, error) {
	return liveLinkGrants(ctx, db, id)
}

func liveLinkGrants(ctx context.Context, q linkQuerier, id string) ([]LinkGrant, error) {
	rows, err := q.QueryContext(ctx, `SELECT g.kind, g.target, g.incarnation, g.mode, g.granted_by, g.granted_at FROM link_grants g
		WHERE g.link_id = ? AND (
			(g.kind = 'status' AND EXISTS (SELECT 1 FROM projects p WHERE p.id = g.target)) OR
			(g.kind = 'deploy-existing' AND g.incarnation != '' AND EXISTS (
				SELECT 1 FROM desired_services s WHERE s.name = g.target AND s.incarnation = g.incarnation)))
		ORDER BY g.kind, g.target`, id)
	if err != nil {
		return nil, fmt.Errorf("store: list link grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []LinkGrant{}
	for rows.Next() {
		var g LinkGrant
		var at int64
		if err := rows.Scan(&g.Kind, &g.Target, &g.incarnation, &g.Mode, &g.GrantedBy, &at); err != nil {
			return nil, fmt.Errorf("store: scan link grant: %w", err)
		}
		g.GrantedAt = linkTime(at)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list link grants: %w", err)
	}
	return out, nil
}

// linkTx runs fn and the audit row in one transaction, so a change that cannot be audited does not happen.
func (db *DB) linkTx(ctx context.Context, op string, audit AuditEntry, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %s: %w", op, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := SaveAuditEntryTx(ctx, tx, audit); err != nil {
		return fmt.Errorf("store: %s: %w", op, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %s: %w", op, err)
	}
	return nil
}

func linkExec(ctx context.Context, tx *sql.Tx, op, query string, args ...any) error {
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("store: %s: %w", op, err)
	}
	return nil
}

func linksLocked(ctx context.Context, tx *sql.Tx) (bool, error) {
	var locked int
	err := tx.QueryRowContext(ctx, `SELECT locked FROM emergency_lock WHERE id = 1`).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, fmt.Errorf("store: read emergency lock: %w", err)
	}
	return locked != 0, nil
}

func refuseLinkWhenLocked(ctx context.Context, tx *sql.Tx) error {
	locked, err := linksLocked(ctx, tx)
	if err == nil && locked {
		return ErrLinkEmergencyLocked
	}
	return err
}

// CreateLink stores a new link as pending.
func (db *DB) CreateLink(ctx context.Context, l Link, audit AuditEntry) error {
	return db.linkTx(ctx, "create link", audit, func(tx *sql.Tx) error {
		if err := refuseLinkWhenLocked(ctx, tx); err != nil {
			return err
		}
		return linkExec(ctx, tx, "create link", `INSERT INTO links (id, name, role, address, state, pair_expires_at, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?)`,
			l.ID, l.Name, l.Role, l.Address, l.PairExpiresAt.Unix(), l.CreatedBy, l.CreatedAt.Unix(), l.CreatedAt.Unix())
	})
}

func pendingLink(ctx context.Context, tx *sql.Tx, id string, now time.Time) (Link, error) {
	if err := refuseLinkWhenLocked(ctx, tx); err != nil {
		return Link{}, err
	}
	l, err := getLink(ctx, tx, id)
	if err != nil {
		return Link{}, err
	}
	if l.State != LinkPending {
		return Link{}, ErrLinkState
	}
	if !now.Before(l.PairExpiresAt) {
		return Link{}, ErrLinkPairingExpired
	}
	return l, nil
}

// SetLinkPeer records which peer proved the invitation. It works once per link.
func (db *DB) SetLinkPeer(ctx context.Context, id, peerName, peerKeyHash string, now time.Time, audit AuditEntry) error {
	return db.linkTx(ctx, "set link peer", audit, func(tx *sql.Tx) error {
		l, err := pendingLink(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if l.PeerKeyHash != "" || peerKeyHash == "" {
			return ErrLinkState
		}
		var used int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE peer_key_hash = ?`, peerKeyHash).Scan(&used); err != nil {
			return fmt.Errorf("store: set link peer: %w", err)
		}
		if used > 0 {
			return ErrLinkPeerKeyUsed
		}
		return linkExec(ctx, tx, "set link peer", `UPDATE links SET peer_name = ?, peer_key_hash = ?, updated_at = ? WHERE id = ?`,
			peerName, peerKeyHash, now.Unix(), id)
	})
}

// ConfirmLinkLocal stores this side's confirmation and grants, and activates the link if the peer confirmed too.
func (db *DB) ConfirmLinkLocal(ctx context.Context, id string, grants []LinkGrant, now time.Time, audit AuditEntry) (Link, error) {
	return db.confirmLink(ctx, id, "local_confirmed_at", now, audit, func(tx *sql.Tx) error {
		return writeLinkGrants(ctx, tx, id, grants, now)
	})
}

// ConfirmLinkPeer stores the peer's confirmation, and activates the link if this side confirmed too.
func (db *DB) ConfirmLinkPeer(ctx context.Context, id string, now time.Time, audit AuditEntry) (Link, error) {
	return db.confirmLink(ctx, id, "peer_confirmed_at", now, audit, func(*sql.Tx) error { return nil })
}

func (db *DB) confirmLink(ctx context.Context, id, column string, now time.Time, audit AuditEntry, extra func(*sql.Tx) error) (Link, error) {
	var out Link
	err := db.linkTx(ctx, "confirm link", audit, func(tx *sql.Tx) error {
		l, err := pendingLink(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if l.PeerKeyHash == "" {
			return ErrLinkState
		}
		if err := extra(tx); err != nil {
			return err
		}
		if err := linkExec(ctx, tx, "confirm link", `UPDATE links SET `+column+` = ?, updated_at = ? WHERE id = ?`, now.Unix(), now.Unix(), id); err != nil {
			return err
		}
		if err := linkExec(ctx, tx, "activate link", `UPDATE links SET state = 'active', state_reason = ''
			WHERE id = ? AND local_confirmed_at > 0 AND peer_confirmed_at > 0`, id); err != nil {
			return err
		}
		out, err = getLink(ctx, tx, id)
		return err
	})
	if err != nil {
		return Link{}, err
	}
	return out, nil
}

// ReplaceLinkGrants swaps the grants of an active or suspended link. With widen false, or while the
// emergency lock is on, only a change that removes access is accepted.
func (db *DB) ReplaceLinkGrants(ctx context.Context, id string, grants []LinkGrant, widen bool, now time.Time, audit AuditEntry) error {
	return db.linkTx(ctx, "replace link grants", audit, func(tx *sql.Tx) error {
		l, err := getLink(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.State != LinkActive && l.State != LinkSuspended {
			return ErrLinkState
		}
		locked, err := linksLocked(ctx, tx)
		if err != nil {
			return err
		}
		if locked || !widen {
			had, err := liveLinkGrants(ctx, tx, id)
			if err != nil {
				return err
			}
			if linkGrantsWiden(had, grants) {
				if locked {
					return ErrLinkEmergencyLocked
				}
				return ErrLinkWiden
			}
		}
		if err := writeLinkGrants(ctx, tx, id, grants, now); err != nil {
			return err
		}
		return linkExec(ctx, tx, "replace link grants", `UPDATE links SET updated_at = ? WHERE id = ?`, now.Unix(), id)
	})
}

func linkGrantsWiden(had, want []LinkGrant) bool {
	modes := map[[2]string]string{}
	for _, g := range had {
		modes[[2]string{g.Kind, g.Target}] = g.Mode
	}
	for _, g := range want {
		mode, ok := modes[[2]string{g.Kind, g.Target}]
		if !ok || (g.Mode != mode && g.Mode != LinkModeAsk) {
			return true
		}
	}
	return false
}

func writeLinkGrants(ctx context.Context, tx *sql.Tx, id string, grants []LinkGrant, now time.Time) error {
	if err := linkExec(ctx, tx, "clear link grants", `DELETE FROM link_grants WHERE link_id = ?`, id); err != nil {
		return err
	}
	for _, g := range grants {
		incarnation, err := linkGrantTarget(ctx, tx, g)
		if err != nil {
			return err
		}
		if err := linkExec(ctx, tx, "save link grant", `INSERT INTO link_grants (link_id, kind, target, incarnation, mode, granted_by, granted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, g.Kind, g.Target, incarnation, g.Mode, g.GrantedBy, now.Unix()); err != nil {
			return err
		}
	}
	return nil
}

// linkGrantTarget checks the target exists and returns the app's incarnation, giving a legacy app row one first.
func linkGrantTarget(ctx context.Context, tx *sql.Tx, g LinkGrant) (string, error) {
	var got string
	var err error
	switch g.Kind {
	case LinkGrantStatus:
		err = tx.QueryRowContext(ctx, `SELECT '' FROM projects WHERE id = ?`, g.Target).Scan(&got)
	case LinkGrantDeployExisting:
		next, genErr := newIncarnation()
		if genErr != nil {
			return "", fmt.Errorf("store: link grant target: %w", genErr)
		}
		if err := linkExec(ctx, tx, "link grant target", `UPDATE desired_services SET incarnation = ? WHERE name = ? AND incarnation = ''`, next, g.Target); err != nil {
			return "", err
		}
		err = tx.QueryRowContext(ctx, `SELECT incarnation FROM desired_services WHERE name = ?`, g.Target).Scan(&got)
	default:
		return "", ErrLinkGrantTarget
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrLinkGrantTarget
	}
	if err != nil {
		return "", fmt.Errorf("store: link grant target: %w", err)
	}
	return got, nil
}

// SuspendLink stops an active link until an admin confirms it again.
func (db *DB) SuspendLink(ctx context.Context, id, reason string, now time.Time, audit AuditEntry) error {
	return db.moveLink(ctx, id, LinkActive, LinkSuspended, reason, now, audit)
}

// ResumeLink makes a suspended link active again. The emergency lock blocks it.
func (db *DB) ResumeLink(ctx context.Context, id string, now time.Time, audit AuditEntry) error {
	return db.moveLink(ctx, id, LinkSuspended, LinkActive, "", now, audit)
}

func (db *DB) moveLink(ctx context.Context, id, from, to, reason string, now time.Time, audit AuditEntry) error {
	return db.linkTx(ctx, "change link state", audit, func(tx *sql.Tx) error {
		if to == LinkActive {
			if err := refuseLinkWhenLocked(ctx, tx); err != nil {
				return err
			}
		}
		l, err := getLink(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.State != from {
			return ErrLinkState
		}
		return linkExec(ctx, tx, "change link state", `UPDATE links SET state = ?, state_reason = ?, updated_at = ? WHERE id = ?`, to, reason, now.Unix(), id)
	})
}

// RevokeLink ends a link for good and deletes its grants in the same transaction. The row stays so its peer
// key cannot be used again. Revoking twice is not an error. With keepKeys the keys of a link that was in use
// stay until FinishRevokeLink, only to tell the peer; otherwise they go now. It returns the link as it was.
func (db *DB) RevokeLink(ctx context.Context, id, reason string, keepKeys bool, now time.Time, audit AuditEntry) (was Link, kept bool, err error) {
	err = db.linkTx(ctx, "revoke link", audit, func(tx *sql.Tx) error {
		if was, err = getLink(ctx, tx, id); err != nil {
			return err
		}
		if err := linkExec(ctx, tx, "revoke link", `UPDATE links SET state = 'revoked', state_reason = ?, updated_at = ? WHERE id = ? AND state != 'revoked'`,
			reason, now.Unix(), id); err != nil {
			return err
		}
		if kept = keepKeys && was.BlobVersion > 0 && was.State != LinkPending; kept {
			return clearLinkAccess(ctx, tx, id)
		}
		return clearLinkData(ctx, tx, id)
	})
	return was, kept, err
}

// RevokedLinksWithKeys returns revoked links whose peer was not told yet. UpdatedAt is the time of the revoke.
func (db *DB) RevokedLinksWithKeys(ctx context.Context) ([]Link, error) {
	return db.queryLinks(ctx, `WHERE state = 'revoked' AND EXISTS (SELECT 1 FROM service_secret_values v WHERE v.service_name = '`+linkSecretsPrefix+`' || links.id)`)
}

// FinishRevokeLink deletes the keys that were kept to tell the peer. It returns ErrLinkState when none are left.
func (db *DB) FinishRevokeLink(ctx context.Context, id string, audit AuditEntry) error {
	return db.linkTx(ctx, "finish link revoke", audit, func(tx *sql.Tx) error {
		l, err := getLink(ctx, tx, id)
		if err != nil {
			return err
		}
		var keys int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_secret_values WHERE service_name = ?`, LinkSecretsKey(id)).Scan(&keys); err != nil {
			return fmt.Errorf("store: finish link revoke: %w", err)
		}
		if l.State != LinkRevoked || keys == 0 {
			return ErrLinkState
		}
		return clearLinkData(ctx, tx, id)
	})
}

// TouchLink records contact with the peer. It reports false when the link is not active.
func (db *DB) TouchLink(ctx context.Context, id string, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE links SET last_seen_at = ? WHERE id = ? AND state = 'active'`, now.Unix(), id)
	if err != nil {
		return false, fmt.Errorf("store: touch link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: touch link: %w", err)
	}
	return n > 0, nil
}

func clearLinkAccess(ctx context.Context, tx *sql.Tx, id string) error {
	if err := linkExec(ctx, tx, "delete link grants", `DELETE FROM link_grants WHERE link_id = ?`, id); err != nil {
		return err
	}
	return linkExec(ctx, tx, "delete link requests", `DELETE FROM link_requests WHERE link_id = ?`, id)
}

func clearLinkData(ctx context.Context, tx *sql.Tx, id string) error {
	if err := clearLinkAccess(ctx, tx, id); err != nil {
		return err
	}
	return deleteServiceSecretsTx(ctx, tx, LinkSecretsKey(id))
}

// DeletePendingLink removes a link that never became active, with its keys.
func (db *DB) DeletePendingLink(ctx context.Context, id string, audit AuditEntry) error {
	return db.linkTx(ctx, "delete pending link", audit, func(tx *sql.Tx) error {
		l, err := getLink(ctx, tx, id)
		if err != nil {
			return err
		}
		if l.State != LinkPending {
			return ErrLinkState
		}
		if err := clearLinkData(ctx, tx, id); err != nil {
			return err
		}
		return linkExec(ctx, tx, "delete pending link", `DELETE FROM links WHERE id = ?`, id)
	})
}

// SaveLinkBlob stores the encrypted link state if version is still current. A revoked link never gets state again.
func (db *DB) SaveLinkBlob(ctx context.Context, id string, version int64, ciphertext []byte, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save link state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	l, err := getLink(ctx, tx, id)
	if err != nil {
		return err
	}
	if l.State == LinkRevoked {
		return ErrLinkState
	}
	if l.BlobVersion != version {
		return ErrLinkBlobConflict
	}
	if err := linkExec(ctx, tx, "save link state", `UPDATE links SET blob_version = blob_version + 1, updated_at = ? WHERE id = ?`, now.Unix(), id); err != nil {
		return err
	}
	if err := saveSecretValue(ctx, tx, LinkSecretsKey(id), LinkStateKey, ciphertext); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save link state: %w", err)
	}
	return nil
}

// LinkRequest is one incoming request from a peer.
type LinkRequest struct {
	LinkID    string
	RequestID string
	Kind      string
	ExpiresAt time.Time
}

// LinkRequestFacts is what a permission decision is made from, read in one transaction.
type LinkRequestFacts struct {
	Link     Link
	Grants   []LinkGrant
	Locked   bool
	Repeated bool
	// InWindow counts this link's requests in the current minute, this one included.
	InWindow int
}

// DecideLinkRequest counts the request, gives decide the current facts and stores the outcome in the same
// transaction, so a revoke or lock can never fall between the check and the record. An allowed request id is spent.
func (db *DB) DecideLinkRequest(ctx context.Context, r LinkRequest, now time.Time, decide func(LinkRequestFacts) (allow bool, audit *AuditEntry, err error)) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: decide link request: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	f, err := linkRequestFacts(ctx, tx, r, now)
	if err != nil {
		return err
	}
	allow, audit, err := decide(f)
	if err != nil {
		return err
	}
	if allow {
		if err := linkExec(ctx, tx, "spend link request", `INSERT INTO link_requests (link_id, request_id, kind, expires_at) VALUES (?, ?, ?, ?)`,
			r.LinkID, r.RequestID, r.Kind, r.ExpiresAt.Unix()); err != nil {
			return err
		}
		if err := linkExec(ctx, tx, "touch link", `UPDATE links SET last_seen_at = ? WHERE id = ?`, now.Unix(), r.LinkID); err != nil {
			return err
		}
	}
	if audit != nil {
		if err := SaveAuditEntryTx(ctx, tx, *audit); err != nil {
			return fmt.Errorf("store: decide link request: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: decide link request: %w", err)
	}
	return nil
}

func linkRequestFacts(ctx context.Context, tx *sql.Tx, r LinkRequest, now time.Time) (LinkRequestFacts, error) {
	var f LinkRequestFacts
	var err error
	if f.Link, err = getLink(ctx, tx, r.LinkID); err != nil {
		return f, err
	}
	minute := now.Unix() / 60
	if err := tx.QueryRowContext(ctx, `UPDATE links SET window_count = CASE WHEN window_start = ? THEN window_count + 1 ELSE 1 END, window_start = ?
		WHERE id = ? RETURNING window_count`, minute, minute, r.LinkID).Scan(&f.InWindow); err != nil {
		return f, fmt.Errorf("store: count link request: %w", err)
	}
	if err := linkExec(ctx, tx, "prune link requests", `DELETE FROM link_requests WHERE expires_at < ?`, now.Unix()); err != nil {
		return f, err
	}
	var seen int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM link_requests WHERE link_id = ? AND request_id = ?`, r.LinkID, r.RequestID).Scan(&seen); err != nil {
		return f, fmt.Errorf("store: check link request: %w", err)
	}
	f.Repeated = seen > 0
	if f.Locked, err = linksLocked(ctx, tx); err != nil {
		return f, err
	}
	f.Grants, err = liveLinkGrants(ctx, tx, r.LinkID)
	return f, err
}

// Incarnation is the life of the app a deploy grant is pinned to.
func (g LinkGrant) Incarnation() string { return g.incarnation }

// LinkExecutionFacts reads the link, its live grants and the emergency lock in one transaction.
func (db *DB) LinkExecutionFacts(ctx context.Context, id string) (LinkRequestFacts, error) {
	var f LinkRequestFacts
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return f, fmt.Errorf("store: link execution facts: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if f.Link, err = getLink(ctx, tx, id); err != nil {
		return f, err
	}
	if f.Locked, err = linksLocked(ctx, tx); err != nil {
		return f, err
	}
	f.Grants, err = liveLinkGrants(ctx, tx, id)
	return f, err
}

// SuspendRestoredLinks marks every active or suspended link in a restored database file as suspended by restore
// and drops unfinished pairings, so one revoked after the backup is always reported. It returns how many were marked.
func SuspendRestoredLinks(ctx context.Context, path string) (int64, error) {
	sdb, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return 0, fmt.Errorf("store: open restored database: %w", err)
	}
	defer func() { _ = sdb.Close() }()
	tx, err := sdb.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: suspend restored links: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'links'`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: inspect restored links: %w", err)
	}
	if n == 0 {
		return 0, nil
	}
	const pending = `(SELECT id FROM links WHERE state = 'pending')`
	const pendingKeys = `(SELECT '` + linkSecretsPrefix + `' || id FROM links WHERE state = 'pending')`
	for _, q := range []string{
		`DELETE FROM service_secret_values WHERE service_name IN ` + pendingKeys,
		`DELETE FROM service_secrets WHERE service_name IN ` + pendingKeys,
		`DELETE FROM link_requests WHERE link_id IN ` + pending,
		`DELETE FROM link_grants WHERE link_id IN ` + pending,
		`DELETE FROM links WHERE state = 'pending'`,
	} {
		if err := linkExec(ctx, tx, "drop restored pairings", q); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE links SET state = 'suspended', state_reason = ? WHERE state IN ('active', 'suspended')`, LinkReasonRestored)
	if err != nil {
		return 0, fmt.Errorf("store: suspend restored links: %w", err)
	}
	suspended, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: suspend restored links: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: suspend restored links: %w", err)
	}
	return suspended, nil
}
