package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const r2StoragePreset = "r2"

type cloudflareR2StorageRequest struct {
	Name         string `json:"name"`
	CreateBucket bool   `json:"create_bucket"`
	DryRun       bool   `json:"dry_run"`
}

// handleCreateCloudflareR2StorageDestination saves a bucket as a storage destination with keys minted here.
func (rt *Router) handleCreateCloudflareR2StorageDestination(w http.ResponseWriter, r *http.Request) {
	// ref: 1afc2ebdf5b6
	d, ok := rt.storageOrNotImplemented(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareR2StorageRequest](w, r, cloudflareR2BodyLimit)
	if !ok {
		return
	}
	// The backup target path owns the permission checks, key minting, cleanup and audit.
	var opts store.StorageOptions
	target, test, ok := rt.createCloudflareR2Target(w, r, cloudflareR2BackupTargetRequest{Name: req.Name, CreateBucket: req.CreateBucket, DryRun: req.DryRun},
		func(ctx context.Context, t store.BackupTarget) error {
			account, _, _ := strings.Cut(strings.TrimPrefix(t.Endpoint, "https://"), ".")
			_, pathStyle, err := normalizeStorageRequest(&storageDestinationRequest{Name: t.Name, Preset: r2StoragePreset, Bucket: t.Bucket, AccountID: account})
			if err != nil {
				return fmt.Errorf("storage preset: %w", err)
			}
			opts = store.StorageOptions{TargetID: t.ID, Preset: r2StoragePreset, PathStyle: pathStyle, AccountID: account}
			return d.Options.SaveStorageOptions(ctx, opts)
		})
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"destination": rt.toStorageResource(r.Context(), d, target, opts, true), "test": test})
}
