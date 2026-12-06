package store

import (
	"context"
	"fmt"
	"time"
)

// Image integrity states.
const (
	ImageStatePresent = "present"
	ImageStateMissing = "missing"
)

// ImageIntegrity is what was last seen of one image an app depends on
// (migrations/3420_image_integrity.sql). DeployID is set for a rollback pin.
type ImageIntegrity struct {
	App            string
	NodeID         string
	Ref            string
	ImageID        string
	DeployID       string
	State          string
	FirstMissingAt time.Time
	NotifiedAt     time.Time
	CheckedAt      time.Time
}

func unixOrZero(t time.Time) int64 {
	// ref: 76522e305756
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func timeFromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0).UTC()
}

// SaveImageIntegrity inserts or replaces the row for (app, node, ref).
func (db *DB) SaveImageIntegrity(ctx context.Context, r ImageIntegrity) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO image_integrity (app, node_id, ref, image_id, deploy_id, state, first_missing_at, notified_at, checked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (app, node_id, ref) DO UPDATE SET
			image_id = excluded.image_id, deploy_id = excluded.deploy_id, state = excluded.state,
			first_missing_at = excluded.first_missing_at, notified_at = excluded.notified_at, checked_at = excluded.checked_at`,
		r.App, r.NodeID, r.Ref, r.ImageID, r.DeployID, r.State, unixOrZero(r.FirstMissingAt), unixOrZero(r.NotifiedAt), unixOrZero(r.CheckedAt))
	if err != nil {
		return fmt.Errorf("store: save image integrity of %q: %w", r.App, err)
	}
	return nil
}

// ListImageIntegrity returns every row, by app then reference.
func (db *DB) ListImageIntegrity(ctx context.Context) ([]ImageIntegrity, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT app, node_id, ref, image_id, deploy_id, state, first_missing_at, notified_at, checked_at
		FROM image_integrity ORDER BY app, ref, node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list image integrity: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ImageIntegrity
	for rows.Next() {
		var (
			r                       ImageIntegrity
			missing, notified, seen int64
		)
		if err := rows.Scan(&r.App, &r.NodeID, &r.Ref, &r.ImageID, &r.DeployID, &r.State, &missing, &notified, &seen); err != nil {
			return nil, fmt.Errorf("store: scan image integrity: %w", err)
		}
		r.FirstMissingAt, r.NotifiedAt, r.CheckedAt = timeFromUnix(missing), timeFromUnix(notified), timeFromUnix(seen)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list image integrity: %w", err)
	}
	return out, nil
}

// DeleteImageIntegrity drops the row for (app, node, ref).
func (db *DB) DeleteImageIntegrity(ctx context.Context, app, nodeID, ref string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM image_integrity WHERE app = ? AND node_id = ? AND ref = ?`, app, nodeID, ref); err != nil {
		return fmt.Errorf("store: delete image integrity of %q: %w", app, err)
	}
	return nil
}

// ListAllRollbackPins returns every app's pins, newest first.
func (db *DB) ListAllRollbackPins(ctx context.Context) ([]RollbackPin, error) {
	return db.queryRollbackPins(ctx, "list all rollback pins", "1 = 1 ORDER BY created_at DESC, deploy_attempt_id DESC")
}
