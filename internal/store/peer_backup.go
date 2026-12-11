package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrPeerPairingCodeInvalid covers unknown, used and expired codes alike.
	ErrPeerPairingCodeInvalid = errors.New("store: peer pairing code is not valid")
	// ErrPeerBackupClientNotFound is returned for an unknown peer credential id.
	ErrPeerBackupClientNotFound = errors.New("store: peer backup client not found")
)

// PeerBackupClient is another instance allowed to store backups here.
type PeerBackupClient struct {
	ID         string
	Name       string
	SecretHash string
	CreatedAt  string
}

// CreatePeerPairingCode stores a code hash and drops codes that can no longer be used.
func (db *DB) CreatePeerPairingCode(ctx context.Context, codeHash string, expiresAt time.Time) error {
	// ref: 3640e9ae5891
	if _, err := db.ExecContext(ctx, `DELETE FROM peer_pairing_codes WHERE used_at > 0 OR expires_at <= ?`, time.Now().Unix()); err != nil {
		return fmt.Errorf("store: prune peer pairing codes: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO peer_pairing_codes (code_hash, expires_at) VALUES (?, ?)`, codeHash, expiresAt.Unix()); err != nil {
		return fmt.Errorf("store: save peer pairing code: %w", err)
	}
	return nil
}

// RedeemPeerPairingCode spends an unused, unexpired code and creates the client in one transaction.
func (db *DB) RedeemPeerPairingCode(ctx context.Context, codeHash string, c PeerBackupClient, now time.Time) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: redeem peer pairing code: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE peer_pairing_codes SET used_at = ? WHERE code_hash = ? AND used_at = 0 AND expires_at > ?`, now.Unix(), codeHash, now.Unix())
	if err != nil {
		return fmt.Errorf("store: spend peer pairing code: %w", err)
	}
	if err := rowsAffectedOrNotFound(res, ErrPeerPairingCodeInvalid, "spend peer pairing code %q", c.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO peer_backup_clients (id, name, secret_hash, created_at) VALUES (?, ?, ?, ?)`, c.ID, c.Name, c.SecretHash, c.CreatedAt); err != nil {
		return fmt.Errorf("store: save peer backup client: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: redeem peer pairing code: %w", err)
	}
	return nil
}

// GetPeerBackupClient returns one peer credential.
func (db *DB) GetPeerBackupClient(ctx context.Context, id string) (PeerBackupClient, error) {
	var c PeerBackupClient
	err := db.QueryRowContext(ctx, `SELECT id, name, secret_hash, created_at FROM peer_backup_clients WHERE id = ?`, id).
		Scan(&c.ID, &c.Name, &c.SecretHash, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PeerBackupClient{}, ErrPeerBackupClientNotFound
	}
	if err != nil {
		return PeerBackupClient{}, fmt.Errorf("store: get peer backup client: %w", err)
	}
	return c, nil
}

// ListPeerBackupClients returns every peer, oldest first.
func (db *DB) ListPeerBackupClients(ctx context.Context) ([]PeerBackupClient, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, secret_hash, created_at FROM peer_backup_clients ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list peer backup clients: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PeerBackupClient
	for rows.Next() {
		var c PeerBackupClient
		if err := rows.Scan(&c.ID, &c.Name, &c.SecretHash, &c.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan peer backup client: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate peer backup clients: %w", err)
	}
	return out, nil
}

// DeletePeerBackupClient revokes a peer; the files it stored stay on disk.
func (db *DB) DeletePeerBackupClient(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM peer_backup_clients WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete peer backup client: %w", err)
	}
	return rowsAffectedOrNotFound(res, ErrPeerBackupClientNotFound, "delete peer backup client %q", id)
}
