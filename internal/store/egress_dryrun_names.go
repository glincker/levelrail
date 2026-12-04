package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// EgressDryRunName is the saved total for one name an app asked for.
type EgressDryRunName struct {
	QName     string
	Reason    string
	Count     int
	FirstSeen time.Time
	LastSeen  time.Time
}

// countEgressDryRunName adds one lookup to its hourly counter.
func countEgressDryRunName(ctx context.Context, tx *sql.Tx, r EgressDryRunRecord) error {
	// ref: 5a46aa495860
	seen := r.SeenAt.UnixNano()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO egress_dryrun_names (app, qname, reason, hour, count, first_seen, last_seen)
		 VALUES (?, ?, ?, ?, 1, ?, ?)
		 ON CONFLICT (app, qname, reason, hour) DO UPDATE SET count = count + 1,
		 first_seen = MIN(first_seen, excluded.first_seen), last_seen = MAX(last_seen, excluded.last_seen)`,
		r.App, r.QName, r.Reason, r.SeenAt.Unix()/int64(time.Hour/time.Second), seen, seen); err != nil {
		return fmt.Errorf("store: count egress dry run name: %w", err)
	}
	return nil
}

// ListEgressDryRunNames returns the totals for one app over the hourly counters touched at or after since.
func (db *DB) ListEgressDryRunNames(ctx context.Context, app string, since time.Time) ([]EgressDryRunName, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT qname, reason, SUM(count), MIN(first_seen), MAX(last_seen) FROM egress_dryrun_names
		 WHERE app = ? AND last_seen >= ? GROUP BY qname, reason ORDER BY qname, reason`, app, unixNanoOrZero(since))
	if err != nil {
		return nil, fmt.Errorf("store: list egress dry run names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []EgressDryRunName{}
	for rows.Next() {
		var n EgressDryRunName
		var first, last int64
		if err := rows.Scan(&n.QName, &n.Reason, &n.Count, &first, &last); err != nil {
			return nil, fmt.Errorf("store: scan egress dry run name: %w", err)
		}
		n.FirstSeen, n.LastSeen = time.Unix(0, first).UTC(), time.Unix(0, last).UTC()
		out = append(out, n)
	}
	return out, rows.Err()
}

// EgressDryRunMark is the newest saved lookup time, or zero when nothing is saved.
func (db *DB) EgressDryRunMark(ctx context.Context) (time.Time, error) {
	var last sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(last_seen) FROM egress_dryrun_names`).Scan(&last); err != nil {
		return time.Time{}, fmt.Errorf("store: egress dry run mark: %w", err)
	}
	if !last.Valid {
		return time.Time{}, nil
	}
	return time.Unix(0, last.Int64).UTC(), nil
}

// sweepEgressDryRunNames applies the same age and row bounds to the counters, oldest first.
func (db *DB) sweepEgressDryRunNames(ctx context.Context, cutoff time.Time, maxRows int) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM egress_dryrun_names WHERE last_seen < ?`, unixNanoOrZero(cutoff)); err != nil {
		return fmt.Errorf("store: sweep egress dry run names by age: %w", err)
	}
	if maxRows <= 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx,
		`DELETE FROM egress_dryrun_names WHERE rowid IN
		 (SELECT rowid FROM egress_dryrun_names ORDER BY last_seen DESC LIMIT -1 OFFSET ?)`, maxRows); err != nil {
		return fmt.Errorf("store: sweep egress dry run names by count: %w", err)
	}
	return nil
}

// DeleteEgressDryRun forgets everything saved for an app, so a new app of the same name starts empty.
func (db *DB) DeleteEgressDryRun(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM egress_dryrun_log WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete egress dry run log for %q: %w", app, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM egress_dryrun_names WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete egress dry run names for %q: %w", app, err)
	}
	return nil
}

// unixNanoOrZero keeps a zero time from overflowing UnixNano.
func unixNanoOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}
