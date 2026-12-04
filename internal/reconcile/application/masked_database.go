package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

type databaseBranchReader interface {
	GetDatabaseBranch(ctx context.Context, name string) (store.DatabaseBranch, error)
}

// checkMaskedCopy refuses to hand an app the credentials of a masked copy that is not finished.
func (c *Controller) checkMaskedCopy(ctx context.Context, dbName string) error {
	// ref: ff86f22370f4
	br, ok := c.databases.(databaseBranchReader)
	if !ok {
		return nil
	}
	b, err := br.GetDatabaseBranch(ctx, dbName)
	if errors.Is(err, store.ErrDatabaseBranchNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check masked copy %q: %w", dbName, err)
	}
	if b.UnfinishedMaskedCopy() {
		return fmt.Errorf("database %q is a masked copy in state %s and cannot be connected yet", dbName, b.State)
	}
	return nil
}
