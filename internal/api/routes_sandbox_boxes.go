package api

import "net/http"

// registerSandboxBoxRoutes lists the Beta sandbox provider routes. All are root only: they spend money and run code.
func (rt *Router) registerSandboxBoxRoutes(mux *http.ServeMux) {
	// ref: 948f8c0a18d6
	// Lists the connected sandbox provider accounts, never a key.
	mux.HandleFunc("GET /api/v1/sandbox/accounts", rt.requireAbility(AbilityRoot, rt.handleListSandboxAccounts))
	// Checks an InstaBox API key and stores it encrypted.
	mux.HandleFunc("POST /api/v1/sandbox/accounts", rt.requireAbility(AbilityRoot, rt.handleAddSandboxAccount))
	// Removes a sandbox account and deletes its stored key; its boxes still expire at the provider.
	mux.HandleFunc("DELETE /api/v1/sandbox/accounts/{id}", rt.requireAbility(AbilityRoot, rt.handleRemoveSandboxAccount))
	// Reads a sandbox account's plan, limits and usage from the provider.
	mux.HandleFunc("GET /api/v1/sandbox/accounts/{id}/plan", rt.requireAbility(AbilityRoot, rt.handleGetSandboxPlan))
	// Lists the boxes of a sandbox account and the limit on boxes created here.
	mux.HandleFunc("GET /api/v1/sandbox/accounts/{id}/boxes", rt.requireAbility(AbilityRoot, rt.handleListSandboxBoxes))
	// Creates a box that is deleted when its lifetime ends.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes", rt.requireAbility(AbilityRoot, rt.handleCreateSandboxBox))
	// Lists the templates, each marked whether the account's plan can use it.
	mux.HandleFunc("GET /api/v1/sandbox/accounts/{id}/templates", rt.requireAbility(AbilityRoot, rt.handleListSandboxTemplates))
	// Pauses a box, keeping its memory.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/pause", rt.requireAbility(AbilityRoot, rt.handlePauseSandboxBox))
	// Resumes a paused box.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/resume", rt.requireAbility(AbilityRoot, rt.handleResumeSandboxBox))
	// Copies a box's disks into a new box that is deleted when its lifetime ends.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/fork", rt.requireAbility(AbilityRoot, rt.handleForkSandboxBox))
	// Saves a box's disks as a snapshot.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/snapshots", rt.requireAbility(AbilityRoot, rt.handleSaveSandboxSnapshot))
	// Lists the snapshots of a sandbox account.
	mux.HandleFunc("GET /api/v1/sandbox/accounts/{id}/snapshots", rt.requireAbility(AbilityRoot, rt.handleListSandboxSnapshots))
	// Deletes a snapshot; needs confirm=<snapshot id>.
	mux.HandleFunc("DELETE /api/v1/sandbox/accounts/{id}/snapshots/{snapshot}", rt.requireAbility(AbilityRoot, rt.handleDeleteSandboxSnapshot))
	// Reads the end of a box's console and its recent operations.
	mux.HandleFunc("GET /api/v1/sandbox/accounts/{id}/boxes/{box}/logs", rt.requireAbility(AbilityRoot, rt.handleSandboxBoxLogs))
	// Runs one command in a box.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/exec", rt.requireAbility(AbilityRoot, rt.handleExecSandboxBox))
	// Publishes an HTTP port of a box, private unless asked otherwise.
	mux.HandleFunc("POST /api/v1/sandbox/accounts/{id}/boxes/{box}/ports", rt.requireAbility(AbilityRoot, rt.handleExposeSandboxPort))
	// Closes a published port of a box; one not created here needs confirm=<box id>.
	mux.HandleFunc("DELETE /api/v1/sandbox/accounts/{id}/boxes/{box}/ports/{port}", rt.requireAbility(AbilityRoot, rt.handleCloseSandboxPort))
	// Deletes a box; one not created here needs confirm=<box id>.
	mux.HandleFunc("DELETE /api/v1/sandbox/accounts/{id}/boxes/{box}", rt.requireAbility(AbilityRoot, rt.handleDeleteSandboxBox))
}
