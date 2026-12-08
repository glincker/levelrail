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

// Errors returned by the connection profile and trusted instance tables.
var (
	ErrConnectionProfileNotFound = errors.New("store: connection profile not found")
	ErrConnectionProfileExists   = errors.New("store: a connection profile with that name already exists")
	ErrTrustedInstanceNotFound   = errors.New("store: trusted instance not found")
)

// ConnectionProfile describes how to reach a machine or provider account. It
// never holds a secret value, only CredentialName. Holder is status: the key id
// of the install that holds the node, empty when none does.
type ConnectionProfile struct {
	ID             string
	Name           string
	Host           string
	Port           int
	User           string
	HostKey        string
	Labels         map[string]string
	Provider       string
	AccountID      string
	MachineID      string
	CredentialName string
	Holder         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TrustedInstance is another installation whose signed documents this one accepts.
type TrustedInstance struct {
	KeyID     string
	PublicKey string
	Label     string
	AddedBy   string
	CreatedAt time.Time
}

// NewConnectionProfileID returns a fresh profile id.
func NewConnectionProfileID() (string, error) {
	// ref: e3b664e2ec7d
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("store: generate connection profile id: %w", err)
	}
	return "cpf_" + hex.EncodeToString(buf), nil
}

const connectionProfileColumns = `id, name, host, port, ssh_user, host_key, labels, provider, account_id, machine_id, credential_name, holder, created_at, updated_at`

func scanConnectionProfile(scan func(...any) error) (ConnectionProfile, error) {
	var p ConnectionProfile
	var labels, created, updated string
	if err := scan(&p.ID, &p.Name, &p.Host, &p.Port, &p.User, &p.HostKey, &labels, &p.Provider, &p.AccountID, &p.MachineID, &p.CredentialName, &p.Holder, &created, &updated); err != nil {
		return ConnectionProfile{}, err
	}
	p.Labels = map[string]string{}
	if labels != "" {
		if err := json.Unmarshal([]byte(labels), &p.Labels); err != nil {
			return ConnectionProfile{}, fmt.Errorf("decode labels: %w", err)
		}
	}
	p.CreatedAt, p.UpdatedAt = parseTimeOrZero(created), parseTimeOrZero(updated)
	return p, nil
}

// CreateConnectionProfile inserts a profile; a taken name is refused.
func (db *DB) CreateConnectionProfile(ctx context.Context, p ConnectionProfile) error {
	labels, err := json.Marshal(nonNilLabels(p.Labels))
	if err != nil {
		return fmt.Errorf("store: create connection profile: %w", err)
	}
	now := formatTime(time.Now())
	_, err = db.ExecContext(ctx, `INSERT INTO connection_profiles (`+connectionProfileColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Host, p.Port, p.User, p.HostKey, string(labels), p.Provider, p.AccountID, p.MachineID, p.CredentialName, p.Holder, now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConnectionProfileExists
		}
		return fmt.Errorf("store: create connection profile %q: %w", p.Name, err)
	}
	return nil
}

// UpdateConnectionProfile replaces every spec field of a profile. The holder is
// status and changes only through SetConnectionProfileHolder.
func (db *DB) UpdateConnectionProfile(ctx context.Context, p ConnectionProfile) error {
	labels, err := json.Marshal(nonNilLabels(p.Labels))
	if err != nil {
		return fmt.Errorf("store: update connection profile: %w", err)
	}
	res, err := db.ExecContext(ctx, `UPDATE connection_profiles SET name = ?, host = ?, port = ?, ssh_user = ?, host_key = ?, labels = ?, provider = ?,
		account_id = ?, machine_id = ?, credential_name = ?, updated_at = ? WHERE id = ?`,
		p.Name, p.Host, p.Port, p.User, p.HostKey, string(labels), p.Provider, p.AccountID, p.MachineID, p.CredentialName, formatTime(time.Now()), p.ID)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrConnectionProfileExists
		}
		return fmt.Errorf("store: update connection profile %q: %w", p.ID, err)
	}
	return rowsAffectedOrNotFound(res, ErrConnectionProfileNotFound, "update connection profile %q", p.ID)
}

// SetConnectionProfileHolder records which install key currently holds the node.
func (db *DB) SetConnectionProfileHolder(ctx context.Context, id, holder string) error {
	res, err := db.ExecContext(ctx, `UPDATE connection_profiles SET holder = ?, updated_at = ? WHERE id = ?`, holder, formatTime(time.Now()), id)
	if err != nil {
		return fmt.Errorf("store: set connection profile holder %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrConnectionProfileNotFound, "set connection profile holder %q", id)
}

// GetConnectionProfile returns one profile by id.
func (db *DB) GetConnectionProfile(ctx context.Context, id string) (ConnectionProfile, error) {
	p, err := scanConnectionProfile(db.QueryRowContext(ctx, `SELECT `+connectionProfileColumns+` FROM connection_profiles WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectionProfile{}, ErrConnectionProfileNotFound
	}
	if err != nil {
		return ConnectionProfile{}, fmt.Errorf("store: get connection profile %q: %w", id, err)
	}
	return p, nil
}

// ListConnectionProfiles returns every profile ordered by name.
func (db *DB) ListConnectionProfiles(ctx context.Context) ([]ConnectionProfile, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+connectionProfileColumns+` FROM connection_profiles ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list connection profiles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ConnectionProfile
	for rows.Next() {
		p, err := scanConnectionProfile(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan connection profile: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteConnectionProfile removes a profile; node links keep a dangling id that readers ignore.
func (db *DB) DeleteConnectionProfile(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM connection_profiles WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete connection profile %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrConnectionProfileNotFound, "delete connection profile %q", id)
}

func nonNilLabels(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// SaveTrustedInstance pins a key; pinning the same key again keeps the first row.
func (db *DB) SaveTrustedInstance(ctx context.Context, t TrustedInstance) error {
	_, err := db.ExecContext(ctx, `INSERT INTO trusted_instances (key_id, public_key, label, added_by, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(key_id) DO NOTHING`, t.KeyID, t.PublicKey, t.Label, t.AddedBy, formatTime(time.Now()))
	if err != nil {
		return fmt.Errorf("store: save trusted instance %q: %w", t.KeyID, err)
	}
	return nil
}

// GetTrustedInstance returns one pinned key.
func (db *DB) GetTrustedInstance(ctx context.Context, keyID string) (TrustedInstance, error) {
	var t TrustedInstance
	var created string
	err := db.QueryRowContext(ctx, `SELECT key_id, public_key, label, added_by, created_at FROM trusted_instances WHERE key_id = ?`, keyID).
		Scan(&t.KeyID, &t.PublicKey, &t.Label, &t.AddedBy, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return TrustedInstance{}, ErrTrustedInstanceNotFound
	}
	if err != nil {
		return TrustedInstance{}, fmt.Errorf("store: get trusted instance %q: %w", keyID, err)
	}
	t.CreatedAt = parseTimeOrZero(created)
	return t, nil
}

// ListTrustedInstances returns every pinned key, oldest first.
func (db *DB) ListTrustedInstances(ctx context.Context) ([]TrustedInstance, error) {
	rows, err := db.QueryContext(ctx, `SELECT key_id, public_key, label, added_by, created_at FROM trusted_instances ORDER BY created_at, key_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list trusted instances: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TrustedInstance
	for rows.Next() {
		var t TrustedInstance
		var created string
		if err := rows.Scan(&t.KeyID, &t.PublicKey, &t.Label, &t.AddedBy, &created); err != nil {
			return nil, fmt.Errorf("store: scan trusted instance: %w", err)
		}
		t.CreatedAt = parseTimeOrZero(created)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteTrustedInstance unpins a key.
func (db *DB) DeleteTrustedInstance(ctx context.Context, keyID string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM trusted_instances WHERE key_id = ?`, keyID)
	if err != nil {
		return fmt.Errorf("store: delete trusted instance %q: %w", keyID, err)
	}
	return rowsAffectedOrNotFound(res, ErrTrustedInstanceNotFound, "delete trusted instance %q", keyID)
}

// UseReleaseRecordHash marks a release record as accepted. It reports false when
// the hash was already used, so a record cannot be replayed.
func (db *DB) UseReleaseRecordHash(ctx context.Context, hash string) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO used_release_records (record_hash, used_at) VALUES (?, ?) ON CONFLICT(record_hash) DO NOTHING`, hash, formatTime(time.Now()))
	if err != nil {
		return false, fmt.Errorf("store: mark release record used: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: mark release record used: %w", err)
	}
	return n == 1, nil
}
