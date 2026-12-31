package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Writing is admin only: it decides who can reach the app.
func (rt *Router) registerDomainAPIKeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/domains/{domain}/key-gate", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetDomainKeyGate))
	mux.HandleFunc("PUT /api/v1/apps/{name}/domains/{domain}/key-gate", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetDomainKeyGate))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/domains/{domain}/key-gate", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleClearDomainKeyGate))
	mux.HandleFunc("GET /api/v1/apps/{name}/domains/{domain}/api-keys", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListDomainAPIKeys))
	mux.HandleFunc("POST /api/v1/apps/{name}/domains/{domain}/api-keys", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleCreateDomainAPIKey))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/domains/{domain}/api-keys/{id}", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRevokeDomainAPIKey))
	mux.HandleFunc("POST /api/v1/apps/{name}/domains/{domain}/api-keys/{id}/rotate", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRotateDomainAPIKey))
	mux.HandleFunc("GET /api/v1/apps/{name}/domains/{domain}/api-keys/{id}/usage", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDomainAPIKeyUsage))
}

// StartAppKeyUsage saves and prunes API key usage until ctx ends.
func (rt *Router) StartAppKeyUsage(ctx context.Context) {
	if rt.appKeys == nil {
		return
	}
	go rt.appKeyMeter.Run(ctx, rt.logger, rt.appKeys,
		func(ctx context.Context) time.Duration {
			return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppKeysFlushSeconds)) * time.Second
		},
		func(ctx context.Context) int {
			return rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppKeysUsageRetentionDays)
		})
}
