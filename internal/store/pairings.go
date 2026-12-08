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
