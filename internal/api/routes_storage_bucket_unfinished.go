package api

import "net/http"

// Upload keys are object names, so listing them needs the same ability as listing objects.
func (rt *Router) registerStorageBucketUnfinishedRoutes(mux *http.ServeMux) {
	// ref: 0a45b68271b2
	mux.HandleFunc("GET /api/v1/storage/buckets/{id}/unfinished", rt.requireAbility(AbilityReadSensitive, rt.handleListBucketUnfinished))
	mux.HandleFunc("POST /api/v1/storage/buckets/{id}/unfinished/remove", rt.requireAbility(AbilityWriteSensitive, rt.handleRemoveBucketUnfinished))
}
