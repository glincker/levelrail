package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The lifecycle a node_provisions row moves through. Recomputed live
// against the provider API and the nodes table on every read
// (internal/api/node_provision.go), not advanced by a background worker.
const (
	NodeProvisionStatusCreating   = "creating"
	NodeProvisionStatusBooting    = "booting"
	NodeProvisionStatusInstalling = "installing"
	NodeProvisionStatusEnrolling  = "enrolling"
	NodeProvisionStatusReady      = "ready"
	NodeProvisionStatusFailed     = "failed"
	NodeProvisionStatusDestroying = "destroying"
	NodeProvisionStatusDestroyed  = "destroyed"
)

// NodeProvision tracks one cloud VM created on an operator's behalf,
// through to the join-token enrollment it's expected to complete.
// Correlated to the real store.Node it produces by Name: the cloud-init
// script sets APP_NODE_NAME to this row's own Name, so the enrolled
// node's Name is how a later read finds it (nodes.name is already
// UNIQUE, migrations/0008_nodes.sql).
type NodeProvision struct {
	ID               string
	Provider         string
	Region           string
	Size             string
	Name             string
	Role             string
	Status           string
	ProviderServerID string
	IPAddress        string
	// NodeID is set once the enrolled node is found by Name.
	NodeID        string
	FailureReason string
	// AccountID is the cloud account whose credential built the VM.
	AccountID string
	CreatedBy string
	TeamID    string
	// Elastic marks a runner the build worker owns; Arch is its os/arch, LeaseGen guards destroy races.
	Elastic   bool
	Arch      string
	LeaseGen  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ErrNodeProvisionNotFound is returned by GetNodeProvision when id
// doesn't match any row.
var ErrNodeProvisionNotFound = errors.New("store: node provision not found")

// NodeProviderSecretsKey is the internal/secrets serviceName a cloud
// provider's API token is stored under (envKey NodeProviderTokenEnvKey),
// mirroring RegistryCredentialSecretsKey's "<kind>/<id>" shape, one
// namespace per provider rather than per provision: the credential is
// platform-wide, entered once in Settings, reused by every provision
// call against that provider.
func NodeProviderSecretsKey(provider string) string {
	return "node-provider/" + provider
}

// NodeProviderTokenEnvKey is the fixed envKey within that namespace.
const NodeProviderTokenEnvKey = "token"

// SaveNodeProvision inserts a new node provision row. IDs are minted by
// the caller before this call, the same "generate before the INSERT"
// pattern BackupTarget/RegistryCredential use.
func (db *DB) SaveNodeProvision(ctx context.Context, p NodeProvision) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO node_provisions (id, provider, region, size, name, role, status, provider_server_id, ip_address, node_id, failure_reason, account_id, created_by, team_id, elastic, lease_gen, arch, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, p.ID, p.Provider, p.Region, p.Size, p.Name, p.Role, p.Status, p.ProviderServerID, p.IPAddress, p.NodeID, p.FailureReason, p.AccountID, p.CreatedBy, p.TeamID, boolToInt(p.Elastic), p.LeaseGen, p.Arch, formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		return fmt.Errorf("store: save node provision %q: %w", p.ID, err)
	}
	return nil
}

// GetNodeProvision returns the node provision with this ID, or
// ErrNodeProvisionNotFound.
func (db *DB) GetNodeProvision(ctx context.Context, id string) (NodeProvision, error) {
	row := db.QueryRowContext(ctx, `
		SELECT id, provider, region, size, name, role, status, provider_server_id, ip_address, node_id, failure_reason, account_id, created_by, team_id, elastic, lease_gen, arch, created_at, updated_at
		FROM node_provisions WHERE id = ?
	`, id)
	p, err := scanNodeProvision(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeProvision{}, ErrNodeProvisionNotFound
	}
	if err != nil {
		return NodeProvision{}, fmt.Errorf("store: get node provision %q: %w", id, err)
	}
	return p, nil
}

// ListNodeProvisions returns every node provision, newest first.
func (db *DB) ListNodeProvisions(ctx context.Context) ([]NodeProvision, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, provider, region, size, name, role, status, provider_server_id, ip_address, node_id, failure_reason, account_id, created_by, team_id, elastic, lease_gen, arch, created_at, updated_at
		FROM node_provisions ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list node provisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []NodeProvision
	for rows.Next() {
		p, err := scanNodeProvision(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan node provision row: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate node provision rows: %w", err)
	}
	return out, nil
}

// UpdateNodeProvisionStatus replaces status, providerServerID, ipAddress,
// nodeID and failureReason for an existing row: the fields internal/api's
// live status recomputation (and CreateServer's own initial result) can
// learn between one write and the next. An empty providerServerID leaves
// the stored value unchanged, since most callers are only updating
// status/ip/node/failure after the server already has one. Returns
// ErrNodeProvisionNotFound if id doesn't exist.
func (db *DB) UpdateNodeProvisionStatus(ctx context.Context, id, status, providerServerID, ipAddress, nodeID, failureReason string, updatedAt time.Time) error {
	res, err := db.ExecContext(ctx, `
		UPDATE node_provisions
		SET status = ?,
		    provider_server_id = CASE WHEN ? != '' THEN ? ELSE provider_server_id END,
		    ip_address = ?, node_id = ?, failure_reason = ?, updated_at = ?
		WHERE id = ?
	`, status, providerServerID, providerServerID, ipAddress, nodeID, failureReason, formatTime(updatedAt), id)
	if err != nil {
		return fmt.Errorf("store: update node provision %q: %w", id, err)
	}
	return rowsAffectedOrNotFound(res, ErrNodeProvisionNotFound, "update node provision %q", id)
}

func scanNodeProvision(scan func(dest ...any) error) (NodeProvision, error) {
	var (
		p                    NodeProvision
		createdAt, updatedAt string
		elastic              int
	)
	if err := scan(&p.ID, &p.Provider, &p.Region, &p.Size, &p.Name, &p.Role, &p.Status,
		&p.ProviderServerID, &p.IPAddress, &p.NodeID, &p.FailureReason, &p.AccountID, &p.CreatedBy, &p.TeamID, &elastic, &p.LeaseGen, &p.Arch, &createdAt, &updatedAt); err != nil {
		return NodeProvision{}, err
	}
	p.Elastic = elastic != 0
	var err error
	if p.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt); err != nil {
		return NodeProvision{}, fmt.Errorf("parse created_at: %w", err)
	}
	if p.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt); err != nil {
		return NodeProvision{}, fmt.Errorf("parse updated_at: %w", err)
	}
	return p, nil
}

// ErrNodeProvisionPendingConflict means another pending elastic create already holds the architecture.
var ErrNodeProvisionPendingConflict = errors.New("store: an elastic create is already pending for this architecture")

// IsNodeProvisionPendingConflict reports whether err came from the one-pending-create unique index.
func IsNodeProvisionPendingConflict(err error) bool {
	return errors.Is(err, ErrNodeProvisionPendingConflict)
}

// SaveElasticNodeProvision inserts an elastic row and maps the pending unique index to ErrNodeProvisionPendingConflict.
func (db *DB) SaveElasticNodeProvision(ctx context.Context, p NodeProvision) error {
	p.Elastic = true
	err := db.SaveNodeProvision(ctx, p)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: node_provisions") {
		return fmt.Errorf("store: save node provision %q: %w", p.ID, ErrNodeProvisionPendingConflict)
	}
	return err
}

// BumpNodeProvisionLease advances lease_gen only when it still equals expected and reports whether it won.
func (db *DB) BumpNodeProvisionLease(ctx context.Context, id string, expected int) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE node_provisions SET lease_gen = lease_gen + 1 WHERE id = ? AND lease_gen = ?`, id, expected)
	if err != nil {
		return false, fmt.Errorf("store: bump node provision lease %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: bump node provision lease %q: %w", id, err)
	}
	return n == 1, nil
}
