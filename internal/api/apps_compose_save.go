package api

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// saveComposeService writes one compose member from the file, but with a revision check against
// the previous row so an env edit made while the deploy ran is merged in, not overwritten.
func (rt *Router) saveComposeService(ctx context.Context, save func(context.Context, store.DesiredService) error, suspended bool, svc store.DesiredService, previous []store.DesiredService) error {
	for _, p := range previous {
		if p.Name != svc.Name {
			continue
		}
		svc.Rev = p.Rev
		_, err := store.SaveRebased(ctx, svc, rt.apps.GetDesiredService, save, func(fresh store.DesiredService) store.DesiredService {
			return store.RebaseEnvColumns(p, svc, fresh)
		})
		return err
	}
	return insertedSaver(rt.appCompose, suspended, save)(ctx, svc)
}

// insertedSaver maps a plain save to its insert-only twin when the store has one, so a new name never overwrites a row made meanwhile.
func insertedSaver(from any, suspended bool, fallback func(context.Context, store.DesiredService) error) func(context.Context, store.DesiredService) error {
	ins, ok := from.(interface {
		InsertDesiredService(ctx context.Context, svc store.DesiredService) error
		InsertSuspendedDesiredService(ctx context.Context, svc store.DesiredService) error
	})
	if !ok {
		return fallback
	}
	if suspended {
		return ins.InsertSuspendedDesiredService
	}
	return ins.InsertDesiredService
}

// A store wrapper that drops the insert methods would silently fall back to the upsert.
var _ interface {
	InsertDesiredService(ctx context.Context, svc store.DesiredService) error
	InsertSuspendedDesiredService(ctx context.Context, svc store.DesiredService) error
} = (*store.DB)(nil)

// keepSavedLimits carries hard limits a redeploy of the file does not set, so limits saved on a service survive it.
// A template deploy carries memory in planTemplateDefaults, which also records where it came from.
func keepSavedLimits(services, previous []store.DesiredService, template bool) {
	prev := make(map[string]*store.ServiceResources, len(previous))
	for _, p := range previous {
		prev[p.Name] = p.Resources
	}
	for i := range services {
		old := prev[services[i].Name]
		if old == nil || (old.NanoCPUs == 0 && (template || old.MemoryBytes == 0)) {
			continue
		}
		res := store.ServiceResources{}
		if services[i].Resources != nil {
			res = *services[i].Resources
		}
		if res.MemoryBytes == 0 && !template {
			res.MemoryBytes, res.SwapMemoryBytes = old.MemoryBytes, old.SwapMemoryBytes
		}
		if res.NanoCPUs == 0 {
			res.NanoCPUs = old.NanoCPUs
		}
		services[i].Resources = &res
	}
}
