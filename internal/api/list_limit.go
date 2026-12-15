package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// defaultListMaxLimit seeds the ceiling when no runtime settings service is wired.
const defaultListMaxLimit = 500

type listCeilingKey struct{}

// listCeiling is the tunable page ceiling, read live on every call.
func (rt *Router) listCeiling(ctx context.Context) int {
	// ref: 66ef6f7aad1d
	return rt.settingInt(ctx, runtimesettings.KeyAPIListMaxLimit, defaultListMaxLimit)
}

// listMaxLimit is the smaller of the tunable ceiling and a route's own cap, so
// routes with a tighter cap keep it while the global ceiling stays adjustable.
func (rt *Router) listMaxLimit(ctx context.Context, fallback int) int {
	return min(rt.listCeiling(ctx), fallback)
}

// listCeilingMiddleware carries the ceiling to pure query parsers that have no Router.
func (rt *Router) listCeilingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), listCeilingKey{}, rt.listCeiling(r.Context()))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ctxListMaxLimit reads the ceiling the middleware stored, the seeded default
// when the request did not pass through it.
func ctxListMaxLimit(ctx context.Context) int {
	if v, ok := ctx.Value(listCeilingKey{}).(int); ok && v > 0 {
		return v
	}
	return defaultListMaxLimit
}
