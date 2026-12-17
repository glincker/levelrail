package pipeline

import "context"

type runIDKey struct{}

// WithRunID carries the run's ID to actions that account per run.
func WithRunID(ctx context.Context, id string) context.Context {
	// ref: 44749bafaaa9
	return context.WithValue(ctx, runIDKey{}, id)
}

// RunIDFrom returns the run ID set by WithRunID, or "".
func RunIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(runIDKey{}).(string)
	return id
}
