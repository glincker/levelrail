package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
)

type importDBAllowKey struct{}

// importDBAllowFrom is the per-request database filter; without one (internal
// callers) every database counts.
func importDBAllowFrom(ctx context.Context) func(string) bool {
	// ref: 2d65ef89ae78
	if f, ok := ctx.Value(importDBAllowKey{}).(func(string) bool); ok {
		return f
	}
	return func(string) bool { return true }
}

// importScopedContext narrows what an import session may see or map to the
// databases the caller can read, so other projects' databases stay hidden.
func (rt *Router) importScopedContext(r *http.Request) (context.Context, error) {
	c, err := rt.newRefCaller(r)
	if err != nil {
		return nil, fmt.Errorf("resolve caller: %w", err)
	}
	ctx := r.Context()
	allow := func(name string) bool {
		ok, err := rt.refAllowed(ctx, c, AbilityRead, databaseRef(name))
		if err != nil {
			// Fail closed: an unknown answer must not reveal the database.
			rt.logger.Warn("api: app import: database visibility check failed", slog.String("error", err.Error()))
			return false
		}
		return ok
	}
	return context.WithValue(ctx, importDBAllowKey{}, allow), nil
}
