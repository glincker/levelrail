package api

import (
	"fmt"
	"maps"
	"net/http"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// connectSearchAPIKey links the API key next to a search engine's URL, which carries no
// credential. The value stays in secrets; a name the app already uses is left alone.
func (rt *Router) connectSearchAPIKey(w http.ResponseWriter, r *http.Request, app, dbName, engine, field string) (bool, error) {
	ctx := r.Context()
	if field != defaultDatabaseAttachmentField || !store.IsSearchEngine(engine) {
		return true, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false, fmt.Errorf("load app: %w", err)
	}
	owned, err := rt.modelOwnedEnv(ctx, app)
	if err != nil {
		return false, fmt.Errorf("check model env names: %w", err)
	}
	envVar := database.ConventionalEnvVar(engine, "password")
	if _, ok := owned[envVar]; ok || existingServiceEnvKeys(svc)[envVar] {
		return true, nil
	}
	ref := store.DatabaseEnvRef{Database: dbName, Field: "password"}
	target := *svc
	target.DatabaseEnv = maps.Clone(svc.DatabaseEnv)
	if target.DatabaseEnv == nil {
		target.DatabaseEnv = map[string]store.DatabaseEnvRef{}
	}
	target.DatabaseEnv[envVar] = ref
	done, ok := rt.envContractWriteGuardService(w, r, svc, &target)
	if !ok {
		return false, nil
	}
	if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, &ref); err != nil {
		return false, err
	}
	done()
	return true, nil
}

// dropAttachmentAPIKey removes the API key link that came with the app's current attachment.
func (rt *Router) dropAttachmentAPIKey(w http.ResponseWriter, r *http.Request, app string) (bool, error) {
	ctx := r.Context()
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return false, err
	}
	att := svc.DatabaseAttachment
	if att == nil || att.Field != defaultDatabaseAttachmentField {
		return true, nil
	}
	for envVar, ref := range svc.DatabaseEnv {
		if ref.Database != att.DatabaseName || ref.Field != "password" {
			continue
		}
		for _, engine := range []string{store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense} {
			if envVar == database.ConventionalEnvVar(engine, "password") {
				target := *svc
				target.DatabaseEnv = maps.Clone(svc.DatabaseEnv)
				delete(target.DatabaseEnv, envVar)
				done, ok := rt.envContractWriteGuardService(w, r, svc, &target)
				if !ok {
					return false, nil
				}
				if err := rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, nil); err != nil {
					return false, err
				}
				done()
				return true, nil
			}
		}
	}
	return true, nil
}
