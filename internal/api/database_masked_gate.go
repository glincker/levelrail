package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// unfinishedMaskedCopy reports whether name is a masked copy that may still hold original values, or the temporary copy
// of a branch refresh, which nobody works with directly.
// Callers must refuse on an error.
func (rt *Router) unfinishedMaskedCopy(ctx context.Context, name string) (bool, error) {
	// ref: f8ed42d4ad10
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return false, nil
	}
	b, err := bs.GetDatabaseBranch(ctx, name)
	if errors.Is(err, store.ErrDatabaseBranchNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("api: check masked copy %q: %w", name, err)
	}
	return b.UnfinishedMaskedCopy() || isRefreshCopy(b), nil
}

// rotateBranchPassword drops the stored server password so a recreated branch generates a new one.
// Cache engines are skipped: their password is written at create time, never generated later.
func (rt *Router) rotateBranchPassword(ctx context.Context, name, engine string) error {
	if rt.secrets == nil {
		return nil
	}
	key, ok := database.PasswordSecretKey(engine)
	if !ok || strings.HasPrefix(key, "REDIS") {
		return nil
	}
	del, ok := rt.secrets.(interface {
		DeleteValue(ctx context.Context, serviceName, envKey string) error
	})
	if !ok {
		return fmt.Errorf("api: rotate password of %q: secret store cannot delete", name)
	}
	// A control plane namespace is never touched through a database name.
	if err := secrets.AppNamespace(name); err != nil {
		return fmt.Errorf("api: rotate password of %q: %w", name, err)
	}
	if err := del.DeleteValue(ctx, name, key); err != nil && !errors.Is(err, store.ErrSecretValueNotFound) {
		return fmt.Errorf("api: rotate password of %q: %w", name, err)
	}
	return nil
}
