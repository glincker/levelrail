package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNodeProviderLinkNotFound is returned when a node has no provider link.
var ErrNodeProviderLinkNotFound = errors.New("store: node provider link not found")

// ErrNodeProviderLinkConflict is returned when the machine already backs another node.
var ErrNodeProviderLinkConflict = errors.New("store: provider machine is already linked to a node")

// NodeProviderLink ties a node to the provider machine behind it.
type NodeProviderLink struct {
	NodeID       string
	AccountID    string
	Provider     string
	MachineID    string
	LastSeenAt   *time.Time
	MissingSince *time.Time
	LastState    string
	ProfileID    string
	// OwnedFirewallRules is a JSON array of the rules this product created at the provider.
	OwnedFirewallRules string
	CreatedAt          time.Time
}

const nodeProviderLinkColumns = `node_id, account_id, provider, machine_id, last_seen_at, missing_since, last_state, profile_id, owned_firewall_rules, created_at`

func scanNodeProviderLink(scan func(...any) error) (NodeProviderLink, error) {
	// ref: 9774ed7aea94
	var l NodeProviderLink
	var seen, missing sql.NullString
	var created string
	if err := scan(&l.NodeID, &l.AccountID, &l.Provider, &l.MachineID, &seen, &missing, &l.LastState, &l.ProfileID, &l.OwnedFirewallRules, &created); err != nil {
		return NodeProviderLink{}, err
	}
	l.LastSeenAt, l.MissingSince = parseNullTime(seen), parseNullTime(missing)
	l.CreatedAt = parseTimeOrZero(created)
	return l, nil
}

func parseNullTime(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	t := parseTimeOrZero(s.String)
	return &t
}

func parseTimeOrZero(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// SaveNodeProviderLink creates or replaces the link of one node. A machine that
// already backs a different node is refused.
func (db *DB) SaveNodeProviderLink(ctx context.Context, l NodeProviderLink) error {
	if l.OwnedFirewallRules == "" {
		l.OwnedFirewallRules = "[]"
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO node_provider_links (node_id, account_id, provider, machine_id, last_state, profile_id, owned_firewall_rules, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET account_id = excluded.account_id, provider = excluded.provider,
			machine_id = excluded.machine_id, last_state = excluded.last_state, profile_id = excluded.profile_id,
			missing_since = NULL`,
		l.NodeID, l.AccountID, l.Provider, l.MachineID, l.LastState, l.ProfileID, l.OwnedFirewallRules, formatTime(time.Now()))
	if err != nil {
		if isUniqueViolation(err) {
			return ErrNodeProviderLinkConflict
		}
		return fmt.Errorf("store: save node provider link %q: %w", l.NodeID, err)
	}
	return nil
}

// GetNodeProviderLink returns the link of one node.
func (db *DB) GetNodeProviderLink(ctx context.Context, nodeID string) (NodeProviderLink, error) {
	l, err := scanNodeProviderLink(db.QueryRowContext(ctx, `SELECT `+nodeProviderLinkColumns+` FROM node_provider_links WHERE node_id = ?`, nodeID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeProviderLink{}, ErrNodeProviderLinkNotFound
	}
	if err != nil {
		return NodeProviderLink{}, fmt.Errorf("store: get node provider link %q: %w", nodeID, err)
	}
	return l, nil
}

// ListNodeProviderLinks returns the links of one account, or of all accounts when accountID is empty.
func (db *DB) ListNodeProviderLinks(ctx context.Context, accountID string) ([]NodeProviderLink, error) {
	q := `SELECT ` + nodeProviderLinkColumns + ` FROM node_provider_links`
	var args []any
	if accountID != "" {
		q += ` WHERE account_id = ?`
		args = append(args, accountID)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY machine_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list node provider links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []NodeProviderLink
	for rows.Next() {
		l, err := scanNodeProviderLink(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan node provider link: %w", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// TouchNodeProviderLink records a successful sighting: it clears missing_since and stores the state.
func (db *DB) TouchNodeProviderLink(ctx context.Context, accountID, machineID, state string, at time.Time) error {
	if _, err := db.ExecContext(ctx, `UPDATE node_provider_links SET last_seen_at = ?, last_state = ?, missing_since = NULL WHERE account_id = ? AND machine_id = ?`,
		formatTime(at), state, accountID, machineID); err != nil {
		return fmt.Errorf("store: touch node provider link: %w", err)
	}
	return nil
}

// SetNodeProviderMissing marks the machine gone at the provider (since non-nil, keeping an earlier mark) or clears the mark.
func (db *DB) SetNodeProviderMissing(ctx context.Context, nodeID string, since *time.Time, state string) error {
	var err error
	if since == nil {
		_, err = db.ExecContext(ctx, `UPDATE node_provider_links SET missing_since = NULL WHERE node_id = ?`, nodeID)
	} else {
		_, err = db.ExecContext(ctx, `UPDATE node_provider_links SET missing_since = COALESCE(missing_since, ?), last_state = ? WHERE node_id = ?`,
			formatTime(*since), state, nodeID)
	}
	if err != nil {
		return fmt.Errorf("store: set node provider missing: %w", err)
	}
	return nil
}

// SetNodeProviderOwnedRules replaces the persisted list of firewall rules this product created.
func (db *DB) SetNodeProviderOwnedRules(ctx context.Context, nodeID, rulesJSON string) error {
	res, err := db.ExecContext(ctx, `UPDATE node_provider_links SET owned_firewall_rules = ? WHERE node_id = ?`, rulesJSON, nodeID)
	if err != nil {
		return fmt.Errorf("store: set owned firewall rules: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNodeProviderLinkNotFound
	}
	return nil
}

// DeleteNodeProviderLink removes the link of a node and reports whether a row was removed, so concurrent callers can tell who won.
func (db *DB) DeleteNodeProviderLink(ctx context.Context, nodeID string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM node_provider_links WHERE node_id = ?`, nodeID)
	if err != nil {
		return false, fmt.Errorf("store: delete node provider link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: delete node provider link: %w", err)
	}
	return n > 0, nil
}
