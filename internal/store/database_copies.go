package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

// Roles of a database copy.
const (
	DatabaseCopyPrimary = "primary"
	DatabaseCopyReplica = "replica"
)

// DatabaseCopyPending is the state of a copy nothing has built yet.
const DatabaseCopyPending = "pending"

var (
	// ErrDatabaseCopyNotFound means the database has no copy on that node.
	ErrDatabaseCopyNotFound = errors.New("store: database copy not found")
	// ErrDatabaseCopyConflict means the zone or node already holds this database.
	ErrDatabaseCopyConflict = errors.New("store: zone or node already holds this database")
	// ErrDatabaseCopyIsPrimary means the call only works on a replica.
	ErrDatabaseCopyIsPrimary = errors.New("store: the primary copy cannot be removed")
	// ErrDatabaseHasCopies means the writer cannot be moved as if it were the only copy.
	ErrDatabaseHasCopies = errors.New("store: the database has copies and cannot be moved")
	// ErrDatabaseFenceUnproven means nothing says the old writer can no longer write.
	ErrDatabaseFenceUnproven = errors.New("store: the old writer must be stopped or marked lost before the fence moves")
)

// FenceProof is the caller's statement about the writer a bump replaces.
type FenceProof string

// A bump accepts only these statements.
const (
	FenceHolderStopped FenceProof = "holder-stopped"
	FenceHolderLost    FenceProof = "holder-lost"
)

// DatabaseCopy is one node's copy of a database.
type DatabaseCopy struct {
	DatabaseName string
	NodeID       string
	Zone         string
	Role         string
	State        string
	// LagBytes is nil while the lag is unknown.
	LagBytes   *int64
	FenceEpoch uint64
}

// DatabaseFence says which writer of a database may be started.
type DatabaseFence struct {
	// Epoch is 0 when copies exist without a fence record, which authorizes nothing.
	Epoch uint64
	// Incarnation separates a recreated database from the one an agent remembers.
	Incarnation   string
	Replicas      int
	HasPrimary    bool
	PrimaryNodeID string
	PrimaryEpoch  uint64
}

// GetDatabaseFence returns nil when name has no copies and was never fenced.
func (db *DB) GetDatabaseFence(ctx context.Context, name string) (*DatabaseFence, error) {
	// ref: 54e9357e3b5a
	// One statement, so the epoch and the writer row come from one snapshot.
	var f DatabaseFence
	var primary sql.NullString
	var primaryEpoch sql.NullInt64
	err := db.QueryRowContext(ctx, `
		SELECT
			COALESCE((SELECT epoch FROM database_fences WHERE database_name = ?1), 0),
			COALESCE((SELECT incarnation FROM database_fences WHERE database_name = ?1), ''),
			(SELECT COUNT(*) FROM database_copies WHERE database_name = ?1 AND role = 'replica'),
			(SELECT node_id FROM database_copies WHERE database_name = ?1 AND role = 'primary'),
			(SELECT fence_epoch FROM database_copies WHERE database_name = ?1 AND role = 'primary')
	`, name).Scan(&f.Epoch, &f.Incarnation, &f.Replicas, &primary, &primaryEpoch)
	if err != nil {
		return nil, fmt.Errorf("store: get fence of database %q: %w", name, err)
	}
	f.HasPrimary = primary.Valid
	f.PrimaryNodeID = primary.String
	f.PrimaryEpoch = uint64(max(primaryEpoch.Int64, 0)) //nolint:gosec // clamped to non negative
	if f.Epoch == 0 && f.Replicas == 0 && !f.HasPrimary {
		return nil, nil
	}
	return &f, nil
}

// AddDatabaseCopy records a replica, creating the fence and the writer row on the first one.
func (db *DB) AddDatabaseCopy(ctx context.Context, name, primaryZone, nodeID, zone string) error {
	incarnation := make([]byte, 8)
	if _, err := rand.Read(incarnation); err != nil {
		return fmt.Errorf("store: add copy of database %q: %w", name, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: add copy of database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()

	var primaryNode string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(node_id, '') FROM desired_databases WHERE name = ?`, name).Scan(&primaryNode)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDatabaseNotFound
	}
	if err != nil {
		return fmt.Errorf("store: add copy of database %q: read database: %w", name, err)
	}
	if primaryZone == "" || zone == "" || zone == primaryZone || nodeID == primaryNode {
		return fmt.Errorf("%w: a copy needs its own node in its own zone, apart from the primary", ErrDatabaseCopyConflict)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO database_fences (database_name, incarnation, epoch) VALUES (?, ?, 1)
		ON CONFLICT (database_name) DO NOTHING
	`, name, hex.EncodeToString(incarnation)); err != nil {
		return fmt.Errorf("store: add copy of database %q: fence: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO database_copies (database_name, node_id, zone, role, state, fence_epoch)
		SELECT ?1, ?2, ?3, 'primary', 'ready', epoch FROM database_fences
		WHERE database_name = ?1 AND NOT EXISTS (SELECT 1 FROM database_copies WHERE database_name = ?1 AND role = 'primary')
	`, name, primaryNode, primaryZone); err != nil {
		return fmt.Errorf("store: add copy of database %q: primary row: %w", name, err)
	}
	var taken int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_copies WHERE database_name = ? AND (node_id = ? OR zone = ?)`, name, nodeID, zone).Scan(&taken); err != nil {
		return fmt.Errorf("store: add copy of database %q: check zone: %w", name, err)
	}
	if taken > 0 {
		return ErrDatabaseCopyConflict
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO database_copies (database_name, node_id, zone, role, state, fence_epoch)
		SELECT ?, ?, ?, 'replica', ?, epoch FROM database_fences WHERE database_name = ?
	`, name, nodeID, zone, DatabaseCopyPending, name); err != nil {
		return fmt.Errorf("store: add copy of database %q: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_databases SET has_writer_fence = 1 WHERE name = ?`, name); err != nil {
		return fmt.Errorf("store: add copy of database %q: mark fenced: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: add copy of database %q: commit: %w", name, err)
	}
	return nil
}

// ListDatabaseCopies returns the writer first, then replicas by zone.
func (db *DB) ListDatabaseCopies(ctx context.Context, name string) ([]DatabaseCopy, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT database_name, node_id, zone, role, state, lag_bytes, fence_epoch FROM database_copies
		WHERE database_name = ? ORDER BY role, zone
	`, name)
	if err != nil {
		return nil, fmt.Errorf("store: list copies of database %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DatabaseCopy
	for rows.Next() {
		var c DatabaseCopy
		var lag sql.NullInt64
		if err := rows.Scan(&c.DatabaseName, &c.NodeID, &c.Zone, &c.Role, &c.State, &lag, &c.FenceEpoch); err != nil {
			return nil, fmt.Errorf("store: list copies of database %q: scan: %w", name, err)
		}
		if lag.Valid {
			c.LagBytes = &lag.Int64
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list copies of database %q: %w", name, err)
	}
	return out, nil
}

// SetDatabaseCopyStatus records what was last observed; a nil lag means unknown.
func (db *DB) SetDatabaseCopyStatus(ctx context.Context, name, nodeID, state string, lagBytes *int64) error {
	res, err := db.ExecContext(ctx, `
		UPDATE database_copies SET state = ?, lag_bytes = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE database_name = ? AND node_id = ?
	`, state, lagBytes, name, nodeID)
	if err != nil {
		return fmt.Errorf("store: set copy status of database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set copy status of database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseCopyNotFound
	}
	return nil
}

// DeleteDatabaseCopy removes a replica. A database never fenced again after its
// first epoch goes back to having no fence; a bumped epoch is kept for good.
func (db *DB) DeleteDatabaseCopy(ctx context.Context, name, nodeID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete copy of database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var role string
	err = tx.QueryRowContext(ctx, `SELECT role FROM database_copies WHERE database_name = ? AND node_id = ?`, name, nodeID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDatabaseCopyNotFound
	}
	if err != nil {
		return fmt.Errorf("store: delete copy of database %q: %w", name, err)
	}
	if role == DatabaseCopyPrimary {
		return ErrDatabaseCopyIsPrimary
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM database_copies WHERE database_name = ? AND node_id = ?`, name, nodeID); err != nil {
		return fmt.Errorf("store: delete copy of database %q: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM database_copies WHERE database_name = ?1
		AND NOT EXISTS (SELECT 1 FROM database_copies WHERE database_name = ?1 AND role = 'replica')
		AND EXISTS (SELECT 1 FROM database_fences WHERE database_name = ?1 AND epoch = 1)`, name); err != nil {
		return fmt.Errorf("store: delete copy of database %q: writer row: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM database_fences WHERE database_name = ?1 AND epoch = 1
		AND NOT EXISTS (SELECT 1 FROM database_copies WHERE database_name = ?1)`, name); err != nil {
		return fmt.Errorf("store: delete copy of database %q: fence: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_databases
		SET has_writer_fence = EXISTS (SELECT 1 FROM database_fences WHERE database_name = ?1) WHERE name = ?1`, name); err != nil {
		return fmt.Errorf("store: delete copy of database %q: mark: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete copy of database %q: commit: %w", name, err)
	}
	return nil
}

// LockDatabaseFence keeps the epoch of name from moving until the returned func runs.
// Hold it across reading the fence and starting the writer.
func (db *DB) LockDatabaseFence(name string) func() {
	v, _ := db.fenceLocks.LoadOrStore(name, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// BumpDatabaseFence starts a new epoch. No copy may be started until its row carries it.
// A running writer on an unreachable node cannot be fenced from here, hence the proof.
func (db *DB) BumpDatabaseFence(ctx context.Context, name string, proof FenceProof) (uint64, error) {
	if proof != FenceHolderStopped && proof != FenceHolderLost {
		return 0, ErrDatabaseFenceUnproven
	}
	defer db.LockDatabaseFence(name)()
	var epoch uint64
	err := db.QueryRowContext(ctx, `
		UPDATE database_fences SET epoch = epoch + 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE database_name = ? RETURNING epoch
	`, name).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrDatabaseCopyNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("store: bump fence of database %q: %w", name, err)
	}
	return epoch, nil
}
