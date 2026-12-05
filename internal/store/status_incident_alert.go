package store

import (
	"context"
	"fmt"
	"time"
)

// ListAlertIncidents returns alert incidents that are open, or were resolved or created since since.
func (db *DB) ListAlertIncidents(ctx context.Context, since time.Time) ([]InternalStatusIncident, error) {
	// ref: b261f02fdc1e
	ts := statusTime(since)
	rows, err := db.QueryContext(ctx, internalIncidentColumns+` WHERE source = 'alert' AND (internal_state != 'resolved'
		OR internal_resolved_at >= ? OR created_at >= ?) ORDER BY starts_at DESC`, ts, ts)
	if err != nil {
		return nil, fmt.Errorf("store: list alert incidents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []InternalStatusIncident
	for rows.Next() {
		i, err := scanInternalIncident(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan alert incident: %w", err)
		}
		out = append(out, i)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate alert incidents: %w", err)
	}
	return out, nil
}
