package api

import "net/http"

// registerImageRoutes wires the image inventory, layer breakdown, retention
// GC and signature verification.
func (rt *Router) registerImageRoutes(mux *http.ServeMux) {
	rt.registerImageProtectedTagRoutes(mux)
	mux.HandleFunc("GET /api/v1/images", rt.requireAbility(AbilityRead, rt.handleListImageInventory))
	// Says whether each running outside image still exists in its registry.
	mux.HandleFunc("GET /api/v1/images/upstream", rt.requireAbility(AbilityRead, rt.handleGetImageUpstream))
	// Asks the registries now, skipping images checked recently.
	mux.HandleFunc("POST /api/v1/images/upstream/check", rt.requireAbility(AbilityWrite, rt.handleCheckImageUpstream))
	// Lists the kept image copies and the apps that need each one.
	mux.HandleFunc("GET /api/v1/images/keep", rt.requireAbility(AbilityRead, rt.handleListKeptImages))
	// Shows how far your last image copy job is.
	mux.HandleFunc("GET /api/v1/images/keep/job", rt.requireAbility(AbilityRead, rt.handleGetImageKeepJob))
	// Copies the images named apps run into your own registry as a job. A dry run returns the plan.
	mux.HandleFunc("POST /api/v1/images/keep", rt.requireAbility(AbilityWriteSensitive, rt.handleKeepImages))
	// Removes a kept copy that no app runs or may roll back to.
	mux.HandleFunc("DELETE /api/v1/images/keep/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleRemoveKeptImage))
	mux.HandleFunc("GET /api/v1/images/layers", rt.requireAbility(AbilityRead, rt.handleImageLayerBreakdown))
	mux.HandleFunc("POST /api/v1/images/verify", rt.requireAbility(AbilityWrite, rt.handleImageVerify))
	mux.HandleFunc("POST /api/v1/images/signature-policy/validate", rt.requireAbility(AbilityWrite, rt.handleValidateImageSignaturePolicy))
	// Loads an uploaded docker save archive. Root: it places arbitrary images on a node.
	mux.HandleFunc("POST /api/v1/images/upload", rt.requireAbility(AbilityRoot, rt.handleUploadImage))
	// Pre-pull an image onto a node ahead of a deploy.
	mux.HandleFunc("POST /api/v1/images/prepull", rt.requireAbility(AbilityRoot, rt.handleImagePrepull))
	mux.HandleFunc("POST /api/v1/images/gc", rt.requireAbility(AbilityRoot, rt.handleImageGC))
	mux.HandleFunc("POST /api/v1/images/remove", rt.requireAbility(AbilityRoot, rt.handleImageRemove))
	mux.HandleFunc("GET /api/v1/apps/{name}/image-retention", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetImageRetention))
	mux.HandleFunc("PUT /api/v1/apps/{name}/image-retention", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetImageRetention))
	mux.HandleFunc("POST /api/v1/apps/{name}/image-retention/preview", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handlePreviewImageRetention))
}
