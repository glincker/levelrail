package apiclient

import (
	"context"
	"net/http"
)

const objectStoragePath = "/api/v1/settings/object-storage"

// ObjectStorageSettings is the state of built-in object storage.
type ObjectStorageSettings struct {
	Enabled bool   `json:"enabled"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// GetObjectStorageSettings calls GET /api/v1/settings/object-storage.
func (c *Client) GetObjectStorageSettings(ctx context.Context) (ObjectStorageSettings, error) {
	// ref: 83df41ac6432
	return getJSON[ObjectStorageSettings](ctx, c, objectStoragePath)
}

// SetObjectStorageEnabled calls PUT /api/v1/settings/object-storage.
func (c *Client) SetObjectStorageEnabled(ctx context.Context, enabled bool) (ObjectStorageSettings, error) {
	var out ObjectStorageSettings
	err := c.do(ctx, http.MethodPut, objectStoragePath, map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// RotateBucketKey calls POST /api/v1/storage/buckets/{id}/rotate-key.
func (c *Client) RotateBucketKey(ctx context.Context, id string) (StorageBucket, error) {
	var out StorageBucket
	err := c.do(ctx, http.MethodPost, bucketPath(id)+"/rotate-key", nil, &out)
	return out, err
}
