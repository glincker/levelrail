package store

import (
	"context"
	"fmt"
)

// SetAppIcon stores the app's icon name, or clears it with an empty name.
func (db *DB) SetAppIcon(ctx context.Context, app, icon string) error {
	res, err := db.ExecContext(ctx, `UPDATE desired_services SET icon = ? WHERE name = ?`, icon, app)
	if err != nil {
		return fmt.Errorf("store: set app icon: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("store: set app icon: app %q not found", app)
	}
	return nil
}
