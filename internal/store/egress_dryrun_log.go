package store

import (
	"context"
	"fmt"
	"time"
)

// EgressDryRunRecord is one persisted lookup an app made through the mesh DNS server.
type EgressDryRunRecord struct {
	App    string    `json:"app"`
	QName  string    `json:"qname"`
	Reason string    `json:"reason,omitempty"`
	SeenAt time.Time `json:"seen_at"`
}

// AppendEgressDryRun stores records in one transaction.
func (db *DB) AppendEgressDryRun(ctx context.Context, recs []EgressDryRunRecord) error {
	if len(recs) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin egress dry run append: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, r := range recs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO egress_dryrun_log (app, qname, reason, seen_at) VALUES (?, ?, ?, ?)`,
			r.App, r.QName, r.Reason, formatTime(r.SeenAt)); err != nil {
			return fmt.Errorf("store: append egress dry run: %w", err)
		}
		if err := countEgressDryRunName(ctx, tx, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListEgressDryRun returns the newest records for one app, newest first.
func (db *DB) ListEgressDryRun(ctx context.Context, app string, limit int) ([]EgressDryRunRecord, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT app, qname, reason, seen_at FROM egress_dryrun_log WHERE app = ? ORDER BY seen_at DESC, id DESC LIMIT ?`, app, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list egress dry run: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []EgressDryRunRecord{}
	for rows.Next() {
		var r EgressDryRunRecord
		var seen string
		if err := rows.Scan(&r.App, &r.QName, &r.Reason, &seen); err != nil {
			return nil, fmt.Errorf("store: scan egress dry run: %w", err)
		}
		r.SeenAt, _ = time.Parse(time.RFC3339Nano, seen)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SweepEgressDryRun deletes rows older than cutoff, then trims the log and the name counters to maxRows each.
// It returns how many log rows were removed.
func (db *DB) SweepEgressDryRun(ctx context.Context, cutoff time.Time, maxRows int) (int64, error) {
	if err := db.sweepEgressDryRunNames(ctx, cutoff, maxRows); err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, `DELETE FROM egress_dryrun_log WHERE seen_at < ?`, formatTime(cutoff))
	if err != nil {
		return 0, fmt.Errorf("store: sweep egress dry run by age: %w", err)
	}
	removed, _ := res.RowsAffected()
	if maxRows > 0 {
		res, err = db.ExecContext(ctx,
			`DELETE FROM egress_dryrun_log WHERE id <= (SELECT id FROM egress_dryrun_log ORDER BY id DESC LIMIT 1 OFFSET ?)`, maxRows)
		if err != nil {
			return removed, fmt.Errorf("store: sweep egress dry run by count: %w", err)
		}
		n, _ := res.RowsAffected()
		removed += n
	}
	return removed, nil
}
