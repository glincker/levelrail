package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"
)

// Pairing kinds shared by the list and revoke surfaces.
const (
	PairingKindCLI    = "cli"
	PairingKindMobile = "mobile"
	PairingKindNode   = "node"
)

// AuditActionPairingRevoked is written when an operator revokes a pending pairing.
const AuditActionPairingRevoked = "pairing.revoked"

// PendingPairing is one unused, unexpired pairing credential. It carries no secret.
type PendingPairing struct {
	Kind      string
	ID        string
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// ListActivePairings returns every unused, unexpired CLI, mobile and node code, newest first.
func (db *DB) ListActivePairings(ctx context.Context, now time.Time) ([]PendingPairing, error) {
	// ref: 2c40cb297e40
	out := []PendingPairing{}
	rows, err := db.QueryContext(ctx, `SELECT id, lookup, owner_user_id, created_at, expires_at
		FROM mobile_pairing_codes WHERE used_at IS NULL AND expires_at > ?`, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, fmt.Errorf("store: list pairing codes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p PendingPairing
		var lookup, created, expires string
		if err := rows.Scan(&p.ID, &lookup, &p.CreatedBy, &created, &expires); err != nil {
			return nil, fmt.Errorf("store: scan pairing code: %w", err)
		}
		p.Kind = PairingKindMobile
		if len(lookup) >= len(CLIPairingLookupPrefix) && lookup[:len(CLIPairingLookupPrefix)] == CLIPairingLookupPrefix {
			p.Kind = PairingKindCLI
		}
		if p.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("store: parse pairing created_at: %w", err)
		}
		if p.ExpiresAt, err = time.Parse(time.RFC3339Nano, expires); err != nil {
			return nil, fmt.Errorf("store: parse pairing expires_at: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list pairing codes: %w", err)
	}
	toks, err := db.ListPendingNodeJoinTokens(ctx, now)
	if err != nil {
		return nil, err
	}
	for _, t := range toks {
		out = append(out, PendingPairing{Kind: PairingKindNode, ID: t.ID, CreatedBy: t.OwnerID, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// RetireApprovedCodes ends every credential userID handed out or approved that is not collected yet:
// phone pairing codes, session links, approved device logins, approved agent sign-ins and MCP
// authorization codes.
// It returns how many it closed. CLI pairing codes have RevokeCLIPairingCodes, which is audited.
func (db *DB) RetireApprovedCodes(ctx context.Context, userID string, now time.Time) (int, error) {
	if userID == "" {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: retire approved codes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	closed := 0
	for _, q := range []struct {
		what, query string
		args        []any
	}{
		{"phone pairing codes", `UPDATE mobile_pairing_codes SET used_at = ? WHERE owner_user_id = ? AND lookup NOT LIKE ? AND used_at IS NULL`,
			[]any{now.UTC().Format(time.RFC3339Nano), userID, CLIPairingLookupPrefix + "%"}},
		// The statuses are the auth library's own.
		{"device logins", `UPDATE theauth_device_codes SET status = 'denied' WHERE status = 'approved'
			AND approver_id = (SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`, []any{userID}},
		{"session links", `DELETE FROM theauth_session_links WHERE consumed_at IS NULL
			AND user_id = (SELECT engine_id FROM authengine_user_map WHERE legacy_id = ?)`, []any{userID}},
		{"agent sign-ins", `UPDATE agent_sign_in_requests SET status = ? WHERE status = ? AND decided_by = ?`,
			[]any{AgentSignInExpired, AgentSignInApproved, userID}},
		{"mcp authorization codes", `UPDATE mcp_oauth_requests SET code_expires_at = ?
			WHERE user_id = ? AND approved = 1 AND code_used_at IS NULL AND code_expires_at > ?`, []any{now.Unix(), userID, now.Unix()}},
	} {
		res, err := tx.ExecContext(ctx, q.query, q.args...)
		if err != nil {
			return 0, fmt.Errorf("store: retire %s: %w", q.what, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("store: retire %s: rows affected: %w", q.what, err)
		}
		closed += int(n)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: retire approved codes: %w", err)
	}
	return closed, nil
}

// RevokePairing expires one pending code of kind at now and reports whether one was closed.
func (db *DB) RevokePairing(ctx context.Context, kind, id string, now time.Time) (bool, error) {
	if id == "" {
		return false, nil
	}
	var res sql.Result
	var err error
	switch kind {
	case PairingKindCLI, PairingKindMobile:
		cmp := "NOT LIKE"
		if kind == PairingKindCLI {
			cmp = "LIKE"
		}
		res, err = db.ExecContext(ctx, `UPDATE mobile_pairing_codes SET expires_at = ?
			WHERE id = ? AND used_at IS NULL AND expires_at > ? AND lookup `+cmp+` ?`,
			now.Add(-time.Second).UTC().Format(time.RFC3339Nano), id, now.UTC().Format(time.RFC3339Nano), CLIPairingLookupPrefix+"%")
	case PairingKindNode:
		var n int64
		n, err = db.RevokePendingNodeJoinTokens(ctx, id, now)
		return n == 1, err
	default:
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: revoke pairing: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: revoke pairing: rows affected: %w", err)
	}
	return n == 1, nil
}
