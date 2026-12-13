package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DatabasePromotionRequested is the open state; only it blocks another promotion of the same database.
const DatabasePromotionRequested = "requested"

// Promotion states after a request: it runs, then ends done or failed.
const (
	DatabasePromotionRunning = "running"
	DatabasePromotionDone    = "done"
	DatabasePromotionFailed  = "failed"
)

// ErrDatabasePromotionState means the promotion was not in the state the move needs.
var ErrDatabasePromotionState = errors.New("store: the promotion is not in the expected state")

// ErrDatabasePromotionOpen means a promotion for the database is already waiting.
var ErrDatabasePromotionOpen = errors.New("store: a promotion of this database is already requested")

// DatabasePromotion is a recorded request to make a replica the writer.
type DatabasePromotion struct {
	ID          string `json:"id"`
	Database    string `json:"database"`
	NodeID      string `json:"node_id"`
	Zone        string `json:"zone"`
	FenceProof  string `json:"fence_proof"`
	FenceEpoch  uint64 `json:"fence_epoch"`
	LagSeconds  *int64 `json:"lag_seconds,omitempty"`
	State       string `json:"state"`
	RequestedBy string `json:"requested_by,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
	Error       string `json:"error,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
	FinishedAt  string `json:"finished_at,omitempty"`
}

// CreateDatabasePromotion records a request; the writer and the fence stay as they are until it is carried out.
func (db *DB) CreateDatabasePromotion(ctx context.Context, p DatabasePromotion) error {
	// ref: 48ba8879639b
	_, err := db.ExecContext(ctx, `INSERT INTO database_promotions
		(id, database_name, node_id, zone, fence_proof, fence_epoch, lag_seconds, state, requested_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Database, p.NodeID, p.Zone, p.FenceProof, p.FenceEpoch, p.LagSeconds, DatabasePromotionRequested, p.RequestedBy)
	if err != nil && isUniqueViolation(err) {
		return ErrDatabasePromotionOpen
	}
	if err != nil {
		return fmt.Errorf("store: create promotion of database %q: %w", p.Database, err)
	}
	return nil
}

// OpenDatabasePromotion returns the waiting request of a database, or nil.
func (db *DB) OpenDatabasePromotion(ctx context.Context, name string) (*DatabasePromotion, error) {
	var p DatabasePromotion
	err := db.QueryRowContext(ctx, `SELECT id, database_name, node_id, zone, fence_proof, fence_epoch, lag_seconds, state, requested_by, created_at
		FROM database_promotions WHERE database_name = ? AND state = ?`, name, DatabasePromotionRequested).
		Scan(&p.ID, &p.Database, &p.NodeID, &p.Zone, &p.FenceProof, &p.FenceEpoch, &p.LagSeconds, &p.State, &p.RequestedBy, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: open promotion of database %q: %w", name, err)
	}
	return &p, nil
}

// MoveDatabasePromotion changes the state of one promotion from one state to the next, so two runners cannot both start it.
func (db *DB) MoveDatabasePromotion(ctx context.Context, id, from, to, errMsg string) error {
	// ref: 7c21d94e0b35
	q := `UPDATE database_promotions SET state = ?, error = ?`
	switch to {
	case DatabasePromotionRunning:
		q += `, started_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`
	case DatabasePromotionDone, DatabasePromotionFailed:
		q += `, finished_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`
	}
	res, err := db.ExecContext(ctx, q+` WHERE id = ? AND state = ?`, to, errMsg, id, from)
	if err != nil {
		return fmt.Errorf("store: move promotion %q to %s: %w", id, to, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDatabasePromotionState
	}
	return nil
}

// LatestDatabasePromotion returns the newest promotion of a database in any state, or nil.
func (db *DB) LatestDatabasePromotion(ctx context.Context, name string) (*DatabasePromotion, error) {
	var p DatabasePromotion
	var started, finished sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, database_name, node_id, zone, fence_proof, fence_epoch, lag_seconds, state, requested_by, created_at, error, started_at, finished_at
		FROM database_promotions WHERE database_name = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, name).
		Scan(&p.ID, &p.Database, &p.NodeID, &p.Zone, &p.FenceProof, &p.FenceEpoch, &p.LagSeconds, &p.State, &p.RequestedBy, &p.CreatedAt, &p.Error, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: latest promotion of database %q: %w", name, err)
	}
	p.StartedAt, p.FinishedAt = started.String, finished.String
	return &p, nil
}
