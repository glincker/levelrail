package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareR2Routes lists the hub R2 routes. Reads need the view action, changes the R2 write action.
func (rt *Router) registerCloudflareR2Routes(mux *http.ServeMux) {
	// ref: 9a45de225418
	// Lists R2 buckets with usage (null when analytics is denied), public exposure and the backup targets that use each.
	mux.HandleFunc("GET /api/v1/cloudflare/r2/buckets", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareR2Scope, rt.hubRead("r2", rt.handleListCloudflareR2Buckets)))
	// Creates a bucket; answers 400 invalid_bucket_name or 409 bucket_exists.
	mux.HandleFunc("POST /api/v1/cloudflare/r2/buckets", rt.requireCloudflareAccess(store.CloudflareActionR2Write, cloudflareR2Scope, rt.hubWrite(hubInvR2, rt.handleCreateCloudflareR2Bucket)))
	// Deletes an empty bucket; answers 409 bucket_not_empty or bucket_in_use unless forced, and needs step-up.
	mux.HandleFunc("DELETE /api/v1/cloudflare/r2/buckets/{name}", rt.requireCloudflareAccess(store.CloudflareActionR2Write, cloudflareR2Scope, rt.hubWrite(hubInvR2, rt.handleDeleteCloudflareR2Bucket)))
	// Turns the r2.dev URL or a custom domain on or off; making a bucket public needs step-up and, for a domain, dns.write on its zone.
	mux.HandleFunc("PUT /api/v1/cloudflare/r2/buckets/{name}/public", rt.requireCloudflareAccess(store.CloudflareActionR2Write, cloudflareR2Scope, rt.hubWrite(hubInvR2, rt.handlePutCloudflareR2Public)))
	// Creates a backup target on a bucket through the normal backup target path; the keys are write only.
	mux.HandleFunc("POST /api/v1/cloudflare/r2/buckets/{name}/backup-target", rt.requireCloudflareAccess(store.CloudflareActionR2Write, cloudflareR2Scope, rt.hubWrite(hubInvR2, rt.handleCreateCloudflareR2BackupTarget)))
	// Creates a storage destination on a bucket with server minted keys; nothing secret is sent or returned.
	mux.HandleFunc("POST /api/v1/cloudflare/r2/buckets/{name}/storage-destination", rt.requireCloudflareAccess(store.CloudflareActionR2Write, cloudflareR2Scope, rt.hubWrite(hubInvR2, rt.handleCreateCloudflareR2StorageDestination)))
}
