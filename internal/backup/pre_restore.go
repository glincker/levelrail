package backup

import (
	"context"
	"errors"
	"fmt"
)

type preRestoreKey struct{}

// WithPreRestore makes RunRestore run step after the restore is recorded and before any data changes.
func WithPreRestore(ctx context.Context, step func(context.Context) error) context.Context {
	// ref: caa36aa7a083
	return context.WithValue(ctx, preRestoreKey{}, step)
}

// PreRestoreRefusal is a step error that already says why the restore did not start.
type PreRestoreRefusal string

func (e PreRestoreRefusal) Error() string { return string(e) }

// RunPreRestore runs the step carried by ctx; a failure means the restore must not start.
func RunPreRestore(ctx context.Context) error {
	step, ok := ctx.Value(preRestoreKey{}).(func(context.Context) error)
	if !ok {
		return nil
	}
	err := step(ctx)
	var refusal PreRestoreRefusal
	if errors.As(err, &refusal) {
		return refusal
	}
	if err != nil {
		return fmt.Errorf("safety backup of the current data failed, the database was not changed: %w", err)
	}
	return nil
}
