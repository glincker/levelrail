package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// EgressDenial is one destination an app tried to reach and the sidecar dropped.
type EgressDenial struct {
	App       string    `json:"app"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Proto     string    `json:"proto"`
	Verdict   string    `json:"verdict"`
	Count     int64     `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// EgressDenialVerdict is the only verdict the sidecar records.
const EgressDenialVerdict = "deny"

// EgressDenialObservation is the new drops seen for one destination since the last collection.
type EgressDenialObservation struct {
	Host  string
	Port  int
	Proto string
	Count int64
}

// RecordEgressDenials adds observations for app and returns the ones never seen before for that app.
func (db *DB) RecordEgressDenials(ctx context.Context, app string, obs []EgressDenialObservation, now time.Time) ([]EgressDenialObservation, error) {
	// ref: d58213064fd6
	if len(obs) == 0 {
		return nil, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin egress denials: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var fresh []EgressDenialObservation
	ts := formatTime(now)
	for _, o := range obs {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM egress_denials WHERE app = ? AND dst = ? AND port = ? AND proto = ?`,
			app, o.Host, o.Port, o.Proto).Scan(&one)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			fresh = append(fresh, o)
			_, err = tx.ExecContext(ctx,
				`INSERT INTO egress_denials (app, dst, port, proto, count, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				app, o.Host, o.Port, o.Proto, max(o.Count, 1), ts, ts)
		case err == nil:
			_, err = tx.ExecContext(ctx,
				`UPDATE egress_denials SET count = count + ?, last_seen = ? WHERE app = ? AND dst = ? AND port = ? AND proto = ?`,
				max(o.Count, 0), ts, app, o.Host, o.Port, o.Proto)
		}
		if err != nil {
			return nil, fmt.Errorf("store: record egress denial: %w", err)
		}
	}
	return fresh, tx.Commit()
}

// ListEgressDenials returns the newest destinations for one app, newest first.
func (db *DB) ListEgressDenials(ctx context.Context, app string, limit int) ([]EgressDenial, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT app, dst, port, proto, count, first_seen, last_seen FROM egress_denials WHERE app = ? ORDER BY last_seen DESC, dst LIMIT ?`, app, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list egress denials: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []EgressDenial{}
	for rows.Next() {
		d := EgressDenial{Verdict: EgressDenialVerdict}
		var first, last string
		if err := rows.Scan(&d.App, &d.Host, &d.Port, &d.Proto, &d.Count, &first, &last); err != nil {
			return nil, fmt.Errorf("store: scan egress denial: %w", err)
		}
		d.FirstSeen, _ = time.Parse(time.RFC3339Nano, first)
		d.LastSeen, _ = time.Parse(time.RFC3339Nano, last)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SweepEgressDenials deletes rows last seen before cutoff, then keeps the newest maxRows.
func (db *DB) SweepEgressDenials(ctx context.Context, cutoff time.Time, maxRows int) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM egress_denials WHERE last_seen < ?`, formatTime(cutoff)); err != nil {
		return fmt.Errorf("store: sweep egress denials by age: %w", err)
	}
	if maxRows > 0 {
		if _, err := db.ExecContext(ctx,
			`DELETE FROM egress_denials WHERE rowid IN (SELECT rowid FROM egress_denials ORDER BY last_seen DESC, rowid DESC LIMIT -1 OFFSET ?)`, maxRows); err != nil {
			return fmt.Errorf("store: sweep egress denials by count: %w", err)
		}
	}
	return nil
}

// DeleteEgressDenials forgets everything saved for an app.
func (db *DB) DeleteEgressDenials(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM egress_denials WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete egress denials: %w", err)
	}
	return nil
}
