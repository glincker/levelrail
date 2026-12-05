package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Service kinds. A build only repository has pipelines, secrets and a git
// source like any app, but every service listing leaves it out.
const (
	KindService   = "service"
	KindBuildOnly = "ci"
)

var (
	// ErrServiceExists means the name is already taken by a service.
	ErrServiceExists = errors.New("store: a service with this name already exists")
	// ErrBuildOnly means a deploy targeted a build only repository.
	ErrBuildOnly = errors.New("this is a build only repository, convert it to a hosted app before deploying")
	// ErrNotBuildOnly means the service is not a build only repository.
	ErrNotBuildOnly = errors.New("store: not a build only repository")
)

func serviceKind(k string) string {
	// ref: 397456f78af0
	if k == KindBuildOnly {
		return KindBuildOnly
	}
	return KindService
}

// BuildOnly reports whether the service must never be deployed.
func (s DesiredService) BuildOnly() bool { return s.Kind == KindBuildOnly }

// CreateBuildOnlyService adds a build only repository, never overwriting an
// existing service.
func (db *DB) CreateBuildOnlyService(ctx context.Context, name string) error {
	return db.saveDesiredService(ctx, DesiredService{Name: name, Kind: KindBuildOnly}, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_services WHERE name = ?`, name).Scan(&n); err != nil {
			return fmt.Errorf("store: check service %q: %w", name, err)
		}
		if n > 0 {
			return ErrServiceExists
		}
		return nil
	}, false)
}

// ListBuildOnlyServices returns every build only repository, ordered by name.
func (db *DB) ListBuildOnlyServices(ctx context.Context) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+desiredServiceColumns+` FROM desired_services WHERE kind = ? ORDER BY name`, KindBuildOnly)
	if err != nil {
		return nil, fmt.Errorf("store: list build only repositories: %w", err)
	}
	return collectDesiredServices(rows)
}

// ConvertBuildOnlyService turns a build only repository into a hosted app under
// the same name, so history and secrets stay. It starts suspended, so nothing
// runs before the first deploy and a start.
func (db *DB) ConvertBuildOnlyService(ctx context.Context, name string, port int) error {
	res, err := db.ExecContext(ctx, `
		UPDATE desired_services SET kind = ?, port = ?, suspended = 1,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE name = ? AND kind = ?`, KindService, port, name, KindBuildOnly)
	if err != nil {
		return fmt.Errorf("store: convert %q to a hosted app: %w", name, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: convert %q to a hosted app: %w", name, err)
	}
	if n == 0 {
		return ErrNotBuildOnly
	}
	return nil
}
