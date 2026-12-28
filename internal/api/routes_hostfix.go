package api

import "net/http"

func (rt *Router) registerHostFixRoutes(mux *http.ServeMux) {
	// ref: 41d34bc3cdb9
	// Previews who owns a volume's files and who the app runs as.
	mux.HandleFunc("GET /api/v1/apps/{name}/volumes/{volume}/owner", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleVolumeOwnerPreview))
	// Stops the app, changes the volume owner and starts it again.
	mux.HandleFunc("POST /api/v1/apps/{name}/volumes/{volume}/owner", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleVolumeOwnerApply))
	// Says whether a source app can be rebuilt for its server's CPU type.
	mux.HandleFunc("GET /api/v1/apps/{name}/platform-fix", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPlatformFix))
	// Sets the build platform to the server's CPU type; a deploy follows separately.
	mux.HandleFunc("POST /api/v1/apps/{name}/platform-fix", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleApplyPlatformFix))
	// Probes the running app and proposes a health check path that answers.
	mux.HandleFunc("GET /api/v1/apps/{name}/health/detect", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetHealthDetect))
	// Saves the path, restarts the app and reverts if the check fails.
	mux.HandleFunc("POST /api/v1/apps/{name}/health/detect", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleApplyHealthDetect))
	// Shows unused space behind the root filesystem of the control plane server.
	mux.HandleFunc("GET /api/v1/nodes/{id}/disk/grow", rt.requireAbilityForResource(AbilityRead, nodeResourceFromPath, rt.handleGetNodeDiskGrow))
	// Grows the root partition and filesystem into that space.
	mux.HandleFunc("POST /api/v1/nodes/{id}/disk/grow", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleApplyNodeDiskGrow))
	// Returns a server's weekly security update window and its last run.
	mux.HandleFunc("GET /api/v1/nodes/{id}/patch/window", rt.requireAbilityForResource(AbilityRead, nodeResourceFromPath, rt.handleGetPatchWindow))
	// Sets or removes the window; inside it updates install on their own.
	mux.HandleFunc("PUT /api/v1/nodes/{id}/patch/window", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetPatchWindow))
	// Says whether the NVIDIA container toolkit can be installed here and how a run is going.
	mux.HandleFunc("GET /api/v1/nodes/{id}/gpu-setup", rt.requireAbilityForResource(AbilityRead, nodeResourceFromPath, rt.handleGetNodeGPUSetup))
	// Installs the toolkit and restarts Docker.
	mux.HandleFunc("POST /api/v1/nodes/{id}/gpu-setup", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleStartNodeGPUSetup))
	// Previews what renaming an app would carry over; renaming itself is not offered yet.
	mux.HandleFunc("GET /api/v1/apps/{name}/rename-plan", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppRenamePlan))
}
