package store

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/startorder"
)

// States of a UPSStopped row.
const (
	UPSStopping    = 0
	UPSStoppedByUs = 1
	UPSTakenOver   = 2
)

// UPSStopped is one resource the ordered stop turned off.
type UPSStopped struct {
	Ref       startorder.Ref
	Stage     int
	State     int
	StoppedAt time.Time
}

// ListUPSStopped returns every row, deepest stage first.
func (db *DB) ListUPSStopped(ctx context.Context) ([]UPSStopped, error) {
	// ref: dad1cbd8ddf5
	rows, err := db.QueryContext(ctx, `SELECT kind, name, stage, state, stopped_at FROM ups_stopped ORDER BY stage DESC, kind, name`)
	if err != nil {
		return nil, fmt.Errorf("store: list ups stopped: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []UPSStopped
	for rows.Next() {
		var s UPSStopped
		var kind, at string
		if err := rows.Scan(&kind, &s.Ref.Name, &s.Stage, &s.State, &at); err != nil {
			return nil, fmt.Errorf("store: scan ups stopped: %w", err)
		}
		s.Ref.Kind = startorder.Kind(kind)
		if s.StoppedAt, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("store: parse ups stopped time: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list ups stopped: %w", err)
	}
	return out, nil
}

// PutUPSStopped records or updates one row.
func (db *DB) PutUPSStopped(ctx context.Context, s UPSStopped) error {
	_, err := db.ExecContext(ctx, `INSERT INTO ups_stopped (kind, name, stage, state, stopped_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (kind, name) DO UPDATE SET stage = excluded.stage, state = excluded.state, stopped_at = excluded.stopped_at`,
		s.Ref.Kind, s.Ref.Name, s.Stage, s.State, s.StoppedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: put ups stopped %s: %w", s.Ref, err)
	}
	return nil
}

// DeleteUPSStopped forgets one row.
func (db *DB) DeleteUPSStopped(ctx context.Context, ref startorder.Ref) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM ups_stopped WHERE kind = ? AND name = ?`, ref.Kind, ref.Name); err != nil {
		return fmt.Errorf("store: delete ups stopped %s: %w", ref, err)
	}
	return nil
}
