package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/appimport"
	"github.com/glincker/levelrail/internal/reconcile/application"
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

// authorizeImportMappings refuses a mapping whose target is a database the
// caller cannot read, answering 404 like an unknown database.
func (rt *Router) authorizeImportMappings(w http.ResponseWriter, r *http.Request, maps []appimport.Mapping) bool {
	if len(maps) == 0 {
		return true
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		rt.internalError(w, "api: app import: list databases failed", err)
		return false
	}
	owner := map[string]string{}
	for _, d := range dbs {
		owner[strings.ToLower(d.Name)] = d.Name
		owner[strings.ToLower(application.DatabaseHost(d.Name, rt.meshZone))] = d.Name
	}
	if rt.externalDatabases != nil {
		ext, err := rt.externalDatabases.ListExternalDatabases(r.Context())
		if err != nil {
			rt.internalError(w, "api: app import: list external databases failed", err)
			return false
		}
		for _, d := range ext {
			owner[strings.ToLower(d.Name)] = d.Name
			if d.Host != "" {
				owner[strings.ToLower(d.Host)] = d.Name
			}
		}
	}
	var refs []resourceRef
	for _, m := range maps {
		if name, ok := owner[strings.ToLower(m.To)]; ok {
			refs = append(refs, databaseRef(name))
		}
	}
	return rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "database not found"), refs...)
}
