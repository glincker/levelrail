package store

import (
	"context"
	"fmt"
	"time"
)

// ReleasedContainer is a container a deploy stopped to make room for its new release.
type ReleasedContainer struct {
	ContainerID   string
	ServiceName   string
	ContainerName string
	// ReleasedAt is shared by the containers of one handoff.
	ReleasedAt time.Time
}

// SaveReleasedContainers records one handoff, all or nothing.
func (db *DB) SaveReleasedContainers(ctx context.Context, containers []ReleasedContainer) error {
	// ref: 70b8e023ada1
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save released containers: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, rc := range containers {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO released_containers
			(container_id, service_name, container_name, released_at) VALUES (?, ?, ?, ?)`,
			rc.ContainerID, rc.ServiceName, rc.ContainerName, rc.ReleasedAt.UnixNano()); err != nil {
			return fmt.Errorf("store: save released container of %q: %w", rc.ServiceName, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save released containers: %w", err)
	}
	return nil
}

// ListReleasedContainers returns the service's recorded containers, latest handoff first.
func (db *DB) ListReleasedContainers(ctx context.Context, service string) ([]ReleasedContainer, error) {
	rows, err := db.QueryContext(ctx, `SELECT container_id, container_name, released_at FROM released_containers
		WHERE service_name = ? ORDER BY released_at DESC, container_name`, service)
	if err != nil {
		return nil, fmt.Errorf("store: list released containers of %q: %w", service, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ReleasedContainer
	for rows.Next() {
		rc := ReleasedContainer{ServiceName: service}
		var at int64
		if err := rows.Scan(&rc.ContainerID, &rc.ContainerName, &at); err != nil {
			return nil, fmt.Errorf("store: scan released container of %q: %w", service, err)
		}
		rc.ReleasedAt = time.Unix(0, at).UTC()
		out = append(out, rc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list released containers of %q: %w", service, err)
	}
	return out, nil
}

// ForgetReleasedContainers drops the service's records once its new release serves.
func (db *DB) ForgetReleasedContainers(ctx context.Context, service string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM released_containers WHERE service_name = ?`, service); err != nil {
		return fmt.Errorf("store: delete released containers of %q: %w", service, err)
	}
	return nil
}

// ForgetReleasedContainer drops the record of a removed container.
func (db *DB) ForgetReleasedContainer(ctx context.Context, containerID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM released_containers WHERE container_id = ?`, containerID); err != nil {
		return fmt.Errorf("store: delete released container: %w", err)
	}
	return nil
}
