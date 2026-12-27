package backup

import (
	"context"
	"fmt"
)

type preRestoreKey struct{}

// WithPreRestore makes RunRestore run step after the restore is recorded and before any data changes.
func WithPreRestore(ctx context.Context, step func(context.Context) error) context.Context {
	// ref: caa36aa7a083
	return context.WithValue(ctx, preRestoreKey{}, step)
}

// RunPreRestore runs the step carried by ctx; a failure means the restore must not start.
func RunPreRestore(ctx context.Context) error {
	step, ok := ctx.Value(preRestoreKey{}).(func(context.Context) error)
	if !ok {
		return nil
	}
	if err := step(ctx); err != nil {
		return fmt.Errorf("safety backup of the current data failed, the database was not changed: %w", err)
	}
	return nil
}
