package store

import (
	"context"
	"database/sql"
	"fmt"
)

// InsertDesiredService creates a brand-new service and returns ErrServiceExists
// when the name is already held, so a row someone else created is never
// overwritten. Updates of rows the caller owns keep using SaveDesiredService.
func (db *DB) InsertDesiredService(ctx context.Context, svc DesiredService) error {
	// ref: dab6ced627e6
	return db.saveDesiredService(ctx, svc, nameFreeInTx(ctx, svc.Name), false)
}

// InsertSuspendedDesiredService is InsertDesiredService that also stores the row suspended.
func (db *DB) InsertSuspendedDesiredService(ctx context.Context, svc DesiredService) error {
	return db.saveDesiredService(ctx, svc, nameFreeInTx(ctx, svc.Name), true)
}

// nameFreeInTx checks inside the write transaction so no create can slip in between check and write.
func nameFreeInTx(ctx context.Context, name string) func(*sql.Tx) error {
	return func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_services WHERE name = ?`, name).Scan(&n); err != nil {
			return fmt.Errorf("store: check service %q: %w", name, err)
		}
		if n > 0 {
			return ErrServiceExists
		}
		return nil
	}
}
