package api

import "net/http"

// registerImageRoutes wires the image inventory, layer breakdown, retention
// GC and signature verification.
func (rt *Router) registerImageRoutes(mux *http.ServeMux) {
	rt.registerImageProtectedTagRoutes(mux)
	mux.HandleFunc("GET /api/v1/images", rt.requireAbility(AbilityRead, rt.handleListImageInventory))
	mux.HandleFunc("GET /api/v1/images/layers", rt.requireAbility(AbilityRead, rt.handleImageLayerBreakdown))
	mux.HandleFunc("POST /api/v1/images/verify", rt.requireAbility(AbilityWrite, rt.handleImageVerify))
	mux.HandleFunc("POST /api/v1/images/signature-policy/validate", rt.requireAbility(AbilityWrite, rt.handleValidateImageSignaturePolicy))
	// Pre-pull an image onto a node ahead of a deploy.
	mux.HandleFunc("POST /api/v1/images/prepull", rt.requireAbility(AbilityRoot, rt.handleImagePrepull))
	mux.HandleFunc("POST /api/v1/images/gc", rt.requireAbility(AbilityRoot, rt.handleImageGC))
	mux.HandleFunc("POST /api/v1/images/remove", rt.requireAbility(AbilityRoot, rt.handleImageRemove))
	mux.HandleFunc("GET /api/v1/apps/{name}/image-retention", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetImageRetention))
	mux.HandleFunc("PUT /api/v1/apps/{name}/image-retention", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetImageRetention))
	mux.HandleFunc("POST /api/v1/apps/{name}/image-retention/preview", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handlePreviewImageRetention))
}
