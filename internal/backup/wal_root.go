package backup

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

type databaseGetter interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

// walRoot is where databaseName's shipped WAL lives. A failed lookup is an
// error: falling back to the name could read an earlier database's WAL.
func walRoot(ctx context.Context, st any, databaseName string) (string, error) {
	// ref: 5f7da7504108
	g, ok := st.(databaseGetter)
	if !ok {
		return databaseName, nil
	}
	d, err := g.GetDesiredDatabase(ctx, databaseName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return databaseName, nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve wal location of %q: %w", databaseName, err)
	}
	return d.WALKeyRoot(), nil
}
