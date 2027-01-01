package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

// saveComposeService writes one compose member from the file, but with a revision check against
// the previous row so an env edit made while the deploy ran is merged in, not overwritten. admit judges every
// row right before it is written; remerge redoes the exposure against a row changed meanwhile.
// It returns the row as written.
func (rt *Router) saveComposeService(ctx context.Context, save func(context.Context, store.DesiredService) error, suspended bool, svc store.DesiredService, previous []store.DesiredService, admit func(context.Context, store.DesiredService) error, remerge func(*store.DesiredService, store.DesiredService)) (store.DesiredService, error) {
	admitted := func(write func(context.Context, store.DesiredService) error) func(context.Context, store.DesiredService) error {
		return func(ctx context.Context, row store.DesiredService) error {
			if err := admit(ctx, row); err != nil {
				return err
			}
			return write(ctx, row)
		}
	}
	for _, p := range previous {
		if p.Name != svc.Name {
			continue
		}
		svc.Rev = p.Rev
		return store.SaveRebased(ctx, svc, rt.apps.GetDesiredService, admitted(save), func(fresh store.DesiredService) store.DesiredService {
			out := store.RebaseEnvColumns(p, svc, fresh)
			if remerge != nil {
				remerge(&out, fresh)
			}
			return out
		})
	}
	return svc, admitted(insertedSaver(rt.appCompose, suspended, save))(ctx, svc)
}

// composeMountCheck is checkGainedMounts for the services of a compose file, a no-op for a live root caller. Only a
// value written out in the file counts as approved: a ${VAR} is filled from what the app holds now.
func (rt *Router) composeMountCheck(r *http.Request, app string, body []byte) (func(context.Context, store.DesiredService) error, error) {
	if rt.callerHasAbility(r, AbilityRoot) {
		return func(context.Context, store.DesiredService) error { return nil }, nil
	}
	file, err := compose.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("read approved compose file: %w", err)
	}
	approved := make(map[string]store.DesiredService, len(file.Services))
	for key, svc := range file.Services {
		env := maps.Clone(map[string]string(svc.Environment))
		maps.DeleteFunc(env, func(_, text string) bool { return strings.Contains(text, "$") })
		approved[app+"-"+key] = store.DesiredService{Env: env}
	}
	return func(ctx context.Context, svc store.DesiredService) error {
		return rt.checkGainedMounts(ctx, svc, approved[svc.Name])
	}, nil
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
