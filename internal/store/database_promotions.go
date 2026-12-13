package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DatabasePromotionRequested is the open state; only it blocks another promotion of the same database.
const DatabasePromotionRequested = "requested"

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
