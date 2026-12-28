package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// TransferPlan is a server's monthly provider allowance.
type TransferPlan struct {
	NodeID      string
	AllowanceGB int64
	BillingDay  int
	Direction   string
}

// TransferState is where byte accounting of one server stopped.
type TransferState struct {
	NodeID, Since, LastAt string
	LastRx, LastTx        int64
}

// TransferDay is the bytes one server moved on one UTC day.
type TransferDay struct {
	Day    string
	Rx, Tx int64
}

// GetTransferPlan returns false when the server has no allowance set.
func (db *DB) GetTransferPlan(ctx context.Context, nodeID string) (TransferPlan, bool, error) {
	// ref: 21901c54b970
	p := TransferPlan{NodeID: nodeID}
	err := db.QueryRowContext(ctx, `SELECT allowance_gb, billing_day, direction FROM node_transfer_plans WHERE node_id = ?`, nodeID).
		Scan(&p.AllowanceGB, &p.BillingDay, &p.Direction)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, fmt.Errorf("store: get transfer plan: %w", err)
	}
	return p, true, nil
}

// ListTransferPlans returns every configured allowance.
func (db *DB) ListTransferPlans(ctx context.Context) ([]TransferPlan, error) {
	rows, err := db.QueryContext(ctx, `SELECT node_id, allowance_gb, billing_day, direction FROM node_transfer_plans ORDER BY node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list transfer plans: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []TransferPlan
	for rows.Next() {
		var p TransferPlan
		if err := rows.Scan(&p.NodeID, &p.AllowanceGB, &p.BillingDay, &p.Direction); err != nil {
			return nil, fmt.Errorf("store: scan transfer plan: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// SetTransferPlan stores the allowance; 0 GB removes it.
func (db *DB) SetTransferPlan(ctx context.Context, p TransferPlan) error {
	var err error
	if p.AllowanceGB <= 0 {
		_, err = db.ExecContext(ctx, `DELETE FROM node_transfer_plans WHERE node_id = ?`, p.NodeID)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO node_transfer_plans (node_id, allowance_gb, billing_day, direction) VALUES (?,?,?,?)
ON CONFLICT(node_id) DO UPDATE SET allowance_gb = excluded.allowance_gb, billing_day = excluded.billing_day, direction = excluded.direction`,
			p.NodeID, p.AllowanceGB, p.BillingDay, p.Direction)
	}
	if err != nil {
		return fmt.Errorf("store: set transfer plan: %w", err)
	}
	return nil
}

// GetTransferState returns false before the first reading of a server.
func (db *DB) GetTransferState(ctx context.Context, nodeID string) (TransferState, bool, error) {
	s := TransferState{NodeID: nodeID}
	err := db.QueryRowContext(ctx, `SELECT since, last_at, last_rx, last_tx FROM node_transfer_state WHERE node_id = ?`, nodeID).
		Scan(&s.Since, &s.LastAt, &s.LastRx, &s.LastTx)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil
	}
	if err != nil {
		return s, false, fmt.Errorf("store: get transfer state: %w", err)
	}
	return s, true, nil
}

// RecordTransfer adds the day totals and moves the cursor in one transaction, so no bytes count twice.
func (db *DB) RecordTransfer(ctx context.Context, s TransferState, days []TransferDay) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: record transfer: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	for _, d := range days {
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_transfer_days (node_id, day, rx_bytes, tx_bytes) VALUES (?,?,?,?)
ON CONFLICT(node_id, day) DO UPDATE SET rx_bytes = rx_bytes + excluded.rx_bytes, tx_bytes = tx_bytes + excluded.tx_bytes`,
			s.NodeID, d.Day, d.Rx, d.Tx); err != nil {
			return fmt.Errorf("store: record transfer day: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO node_transfer_state (node_id, since, last_at, last_rx, last_tx) VALUES (?,?,?,?,?)
ON CONFLICT(node_id) DO UPDATE SET last_at = excluded.last_at, last_rx = excluded.last_rx, last_tx = excluded.last_tx`,
		s.NodeID, s.Since, s.LastAt, s.LastRx, s.LastTx); err != nil {
		return fmt.Errorf("store: record transfer state: %w", err)
	}
	return tx.Commit()
}

// PruneTransferDays drops day rows older than beforeDay (YYYY-MM-DD).
func (db *DB) PruneTransferDays(ctx context.Context, beforeDay string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM node_transfer_days WHERE day < ?`, beforeDay); err != nil {
		return fmt.Errorf("store: prune transfer days: %w", err)
	}
	return nil
}

// SumTransfer adds the days from fromDay (YYYY-MM-DD) on.
func (db *DB) SumTransfer(ctx context.Context, nodeID, fromDay string) (rx, tx int64, err error) {
	err = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(rx_bytes),0), COALESCE(SUM(tx_bytes),0) FROM node_transfer_days WHERE node_id = ? AND day >= ?`,
		nodeID, fromDay).Scan(&rx, &tx)
	if err != nil {
		return 0, 0, fmt.Errorf("store: sum transfer: %w", err)
	}
	return rx, tx, nil
}
