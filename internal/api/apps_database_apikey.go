package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// connectSearchAPIKey links the API key next to a search engine's URL, which carries no
// credential. The value stays in secrets; a name the app already uses is left alone.
func (rt *Router) connectSearchAPIKey(ctx context.Context, app, dbName, engine, field string) error {
	if field != defaultDatabaseAttachmentField || !store.IsSearchEngine(engine) {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	owned, err := rt.modelOwnedEnv(ctx, app)
	if err != nil {
		return fmt.Errorf("check model env names: %w", err)
	}
	envVar := database.ConventionalEnvVar(engine, "password")
	if _, ok := owned[envVar]; ok || existingServiceEnvKeys(svc)[envVar] {
		return nil
	}
	return rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, &store.DatabaseEnvRef{Database: dbName, Field: "password"})
}

// dropAttachmentAPIKey removes the API key link that came with the app's current attachment.
func (rt *Router) dropAttachmentAPIKey(ctx context.Context, app string) error {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return err
	}
	att := svc.DatabaseAttachment
	if att == nil || att.Field != defaultDatabaseAttachmentField {
		return nil
	}
	for envVar, ref := range svc.DatabaseEnv {
		if ref.Database != att.DatabaseName || ref.Field != "password" {
			continue
		}
		for _, engine := range []string{store.EngineMeilisearch, store.EngineQdrant, store.EngineTypesense} {
			if envVar == database.ConventionalEnvVar(engine, "password") {
				return rt.apps.SetServiceDatabaseEnvVar(ctx, app, envVar, nil)
			}
		}
	}
	return nil
}
