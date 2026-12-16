package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrSSHKeyNotFound is returned when no account SSH key has that id.
	ErrSSHKeyNotFound = errors.New("store: ssh key not found")
	// ErrSSHKeyConflict is returned when the name or the fingerprint is already stored.
	ErrSSHKeyConflict = errors.New("store: ssh key name or fingerprint already exists")
)

// AccountSSHKey is a stored public key; there is no private half.
type AccountSSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PublicKey   string `json:"public_key"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   string `json:"created_at"`
	CreatedBy   string `json:"created_by,omitempty"`
}

// ListAccountSSHKeys returns every key, oldest first.
func (db *DB) ListAccountSSHKeys(ctx context.Context) ([]AccountSSHKey, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, public_key, key_type, fingerprint, created_at, created_by
		FROM account_ssh_keys ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list ssh keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []AccountSSHKey{}
	for rows.Next() {
		var k AccountSSHKey
		if err := rows.Scan(&k.ID, &k.Name, &k.PublicKey, &k.KeyType, &k.Fingerprint, &k.CreatedAt, &k.CreatedBy); err != nil {
			return nil, fmt.Errorf("store: scan ssh key: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list ssh keys: %w", err)
	}
	return out, nil
}

// CreateAccountSSHKey stores k, assigning its id and creation time.
func (db *DB) CreateAccountSSHKey(ctx context.Context, k AccountSSHKey) (AccountSSHKey, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return AccountSSHKey{}, fmt.Errorf("store: generate ssh key id: %w", err)
	}
	k.ID = "sshk_" + hex.EncodeToString(buf)
	k.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	_, err := db.ExecContext(ctx, `INSERT INTO account_ssh_keys (id, name, public_key, key_type, fingerprint, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, k.ID, k.Name, k.PublicKey, k.KeyType, k.Fingerprint, k.CreatedAt, k.CreatedBy)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return AccountSSHKey{}, ErrSSHKeyConflict
		}
		return AccountSSHKey{}, fmt.Errorf("store: create ssh key: %w", err)
	}
	return k, nil
}

// DeleteAccountSSHKey removes the key and returns it so the caller can audit what went.
func (db *DB) DeleteAccountSSHKey(ctx context.Context, id string) (AccountSSHKey, error) {
	var k AccountSSHKey
	err := db.QueryRowContext(ctx, `SELECT id, name, public_key, key_type, fingerprint, created_at, created_by
		FROM account_ssh_keys WHERE id = ?`, id).Scan(&k.ID, &k.Name, &k.PublicKey, &k.KeyType, &k.Fingerprint, &k.CreatedAt, &k.CreatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountSSHKey{}, ErrSSHKeyNotFound
	}
	if err != nil {
		return AccountSSHKey{}, fmt.Errorf("store: get ssh key: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM account_ssh_keys WHERE id = ?`, id); err != nil {
		return AccountSSHKey{}, fmt.Errorf("store: delete ssh key: %w", err)
	}
	return k, nil
}
