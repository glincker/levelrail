package api

import "net/http"

func (rt *Router) registerOfflineDriveRoutes(mux *http.ServeMux) {
	// ref: cc008e4827e9
	// Says whether the backup drive is mounted and what is on it. Root: it shows host paths.
	mux.HandleFunc("GET /api/v1/backups/offline-drive", rt.requireAbility(AbilityRoot, rt.handleGetOfflineDrive))
	// Marks and approves the drive at the saved folder.
	mux.HandleFunc("POST /api/v1/backups/offline-drive/approve", rt.requireAbility(AbilityRoot, rt.handleApproveOfflineDrive))
	// Asks for a copy pass now.
	mux.HandleFunc("POST /api/v1/backups/offline-drive/sync", rt.requireAbility(AbilityRoot, rt.handleSyncOfflineDrive))
}
