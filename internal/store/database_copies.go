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

// States of a replica. Only DatabaseCopyStreaming serves reads.
const (
	// DatabaseCopyPending is the state of a copy nothing has built yet.
	DatabaseCopyPending       = "pending"
	DatabaseCopySeeding       = "seeding"
	DatabaseCopySeedingFailed = "seeding_failed"
	DatabaseCopyStreaming     = "streaming"
	DatabaseCopyLagging       = "lagging"
	DatabaseCopyDisconnected  = "disconnected"
	DatabaseCopyUnreachable   = "unreachable"
	DatabaseCopyNeedsReseed   = "needs_reseed"
	DatabaseCopyRemoving      = "removing"
	// DatabaseCopyRemovingForced drops the record even if its node cannot be reached.
	DatabaseCopyRemovingForced = "removing_forced"
)

var (
	// ErrDatabaseCopyNotFound means the database has no copy on that node.
	ErrDatabaseCopyNotFound = errors.New("store: database copy not found")
	// ErrDatabaseCopyConflict means the zone or node already holds this database.
	ErrDatabaseCopyConflict = errors.New("store: zone or node already holds this database")
	// ErrDatabaseCopyIsPrimary means the call only works on a replica.
	ErrDatabaseCopyIsPrimary = errors.New("store: the primary copy cannot be removed")
	// ErrDatabaseHasCopies means the writer cannot be moved as if it were the only copy.
	ErrDatabaseHasCopies = errors.New("store: the database has copies and cannot be moved")
	// ErrDatabaseUpgradeActive means a version upgrade is still running on the database.
	ErrDatabaseUpgradeActive = errors.New("store: an upgrade is running on this database")
	// ErrDatabaseRestoreHeld means a cut off restore may have left the data volume incomplete.
	ErrDatabaseRestoreHeld = errors.New("store: an interrupted restore left the data of this database incomplete")
	// ErrDatabaseMoving means the database is being moved to another node, so nothing else may rewrite its data.
	ErrDatabaseMoving = errors.New("store: the database is being moved to another server")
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
	// LagBytes and LagSeconds are nil while the lag is unknown.
	LagBytes   *int64
	LagSeconds *int64
	Message    string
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
		SELECT database_name, node_id, zone, role, state, lag_bytes, lag_seconds, message, fence_epoch FROM database_copies
		WHERE database_name = ? ORDER BY role, zone
	`, name)
	if err != nil {
		return nil, fmt.Errorf("store: list copies of database %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DatabaseCopy
	for rows.Next() {
		var c DatabaseCopy
		var lag, secs sql.NullInt64
		if err := rows.Scan(&c.DatabaseName, &c.NodeID, &c.Zone, &c.Role, &c.State, &lag, &secs, &c.Message, &c.FenceEpoch); err != nil {
			return nil, fmt.Errorf("store: list copies of database %q: scan: %w", name, err)
		}
		if lag.Valid {
			c.LagBytes = &lag.Int64
		}
		if secs.Valid {
			c.LagSeconds = &secs.Int64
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

// DatabaseCopyReport is one observation of a replica.
type DatabaseCopyReport struct {
	State      string
	Message    string
	LagBytes   *int64
	LagSeconds *int64
}

// ReportDatabaseCopy records an observation. It never undoes a removal request.
func (db *DB) ReportDatabaseCopy(ctx context.Context, name, nodeID string, r DatabaseCopyReport) error {
	_, err := db.ExecContext(ctx, `
		UPDATE database_copies SET state = ?, message = ?, lag_bytes = ?, lag_seconds = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE database_name = ? AND node_id = ? AND role = 'replica' AND state NOT IN (?, ?)
	`, r.State, r.Message, r.LagBytes, r.LagSeconds, name, nodeID, DatabaseCopyRemoving, DatabaseCopyRemovingForced)
	if err != nil {
		return fmt.Errorf("store: report copy of database %q: %w", name, err)
	}
	return nil
}

// RequestDatabaseCopyRemoval marks a replica for the reconciler to tear down.
func (db *DB) RequestDatabaseCopyRemoval(ctx context.Context, name, nodeID string, force bool) error {
	state := DatabaseCopyRemoving
	if force {
		state = DatabaseCopyRemovingForced
	}
	res, err := db.ExecContext(ctx, `
		UPDATE database_copies SET state = ?, message = '', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE database_name = ? AND node_id = ? AND role = 'replica'
	`, state, name, nodeID)
	if err != nil {
		return fmt.Errorf("store: request removal of a copy of database %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: request removal of a copy of database %q: rows affected: %w", name, err)
	}
	if n == 0 {
		return ErrDatabaseCopyNotFound
	}
	return nil
}

// ListReplicaDatabaseCopies returns every replica of every database.
func (db *DB) ListReplicaDatabaseCopies(ctx context.Context) ([]DatabaseCopy, error) {
	rows, err := db.QueryContext(ctx, `SELECT database_name FROM database_copies WHERE role = 'replica' GROUP BY database_name ORDER BY database_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list replica copies: %w", err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: list replica copies: scan: %w", err)
		}
		names = append(names, n)
	}
	if err := closeRows(rows); err != nil {
		return nil, fmt.Errorf("store: list replica copies: %w", err)
	}
	var out []DatabaseCopy
	for _, n := range names {
		copies, err := db.ListDatabaseCopies(ctx, n)
		if err != nil {
			return nil, err
		}
		for _, c := range copies {
			if c.Role == DatabaseCopyReplica {
				out = append(out, c)
			}
		}
	}
	return out, nil
}

// NodeHasDatabaseCopy reports whether any database copy, writer or replica, sits on the node.
func (db *DB) NodeHasDatabaseCopy(ctx context.Context, nodeID string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_copies WHERE node_id = ?`, nodeID).Scan(&n); err != nil {
		return false, fmt.Errorf("store: count database copies on node %q: %w", nodeID, err)
	}
	return n > 0, nil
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM database_mesh_ports WHERE database_name = ?1 AND for_copies = 1
		AND NOT EXISTS (SELECT 1 FROM database_copies WHERE database_name = ?1 AND role = 'replica')`, name); err != nil {
		return fmt.Errorf("store: delete copy of database %q: mesh port: %w", name, err)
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

// ErrDatabaseFenceMoved means the epoch is not the one the caller expected.
var ErrDatabaseFenceMoved = errors.New("store: the writer fence moved since the caller read it")

// FenceDatabaseWriter moves the epoch past expected while no copy carries the new one, so no node is the writer.
// Anything started from the old epoch is refused from here on.
func (db *DB) FenceDatabaseWriter(ctx context.Context, name string, expected uint64) (uint64, error) {
	defer db.LockDatabaseFence(name)()
	var epoch uint64
	err := db.QueryRowContext(ctx, `
		UPDATE database_fences SET epoch = epoch + 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE database_name = ? AND epoch = ? RETURNING epoch
	`, name, expected).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrDatabaseFenceMoved
	}
	if err != nil {
		return 0, fmt.Errorf("store: fence writer of database %q: %w", name, err)
	}
	return epoch, nil
}

// PromoteDatabaseCopy makes the replica on newPrimaryNode the writer at epoch, demotes the old writer row and moves the database to that node.
// It refuses when the epoch moved again, so a stale promotion never names a writer.
func (db *DB) PromoteDatabaseCopy(ctx context.Context, name, newPrimaryNode string, epoch uint64) error {
	defer db.LockDatabaseFence(name)()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: promote copy of database %q: begin: %w", name, err)
	}
	defer func() { _ = tx.Rollback() }()
	var current uint64
	if err := tx.QueryRowContext(ctx, `SELECT epoch FROM database_fences WHERE database_name = ?`, name).Scan(&current); err != nil {
		return fmt.Errorf("store: promote copy of database %q: read fence: %w", name, err)
	}
	if current != epoch {
		return ErrDatabaseFenceMoved
	}
	var role string
	if err := tx.QueryRowContext(ctx, `SELECT role FROM database_copies WHERE database_name = ? AND node_id = ?`, name, newPrimaryNode).Scan(&role); errors.Is(err, sql.ErrNoRows) {
		return ErrDatabaseCopyNotFound
	} else if err != nil {
		return fmt.Errorf("store: promote copy of database %q: read copy: %w", name, err)
	}
	if role != DatabaseCopyReplica {
		return fmt.Errorf("store: promote copy of database %q: the copy is not a replica", name)
	}
	// The old writer needs a reseed before it can follow the new one; its data stays.
	if _, err := tx.ExecContext(ctx, `UPDATE database_copies SET role = 'replica', state = ?, message = ?
		WHERE database_name = ? AND role = 'primary'`, DatabaseCopyNeedsReseed, "the old writer was fenced by a promotion and must be reseeded", name); err != nil {
		return fmt.Errorf("store: promote copy of database %q: demote: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE database_copies SET role = 'primary', state = 'ready', message = '', fence_epoch = ?
		WHERE database_name = ? AND node_id = ?`, epoch, name, newPrimaryNode); err != nil {
		return fmt.Errorf("store: promote copy of database %q: promote: %w", name, err)
	}
	// The managed writer follows the data, which the caller copied to this node before calling.
	if _, err := tx.ExecContext(ctx, `UPDATE desired_databases SET node_id = ? WHERE name = ?`, newPrimaryNode, name); err != nil {
		return fmt.Errorf("store: promote copy of database %q: move writer node: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: promote copy of database %q: commit: %w", name, err)
	}
	return nil
}
