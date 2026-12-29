package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareR2Domain is one public custom domain of a bucket.
type CloudflareR2Domain struct {
	Domain  string `json:"domain"`
	ZoneID  string `json:"zone_id"`
	Enabled bool   `json:"enabled"`
}

// CloudflareR2Bucket is one bucket; Objects and Bytes are nil when Cloudflare denied the analytics call.
type CloudflareR2Bucket struct {
	Name         string `json:"name"`
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
	CreatedAt    string `json:"created_at"`
	Objects      *int64 `json:"objects"`
	Bytes        *int64 `json:"bytes"`
	Public       struct {
		R2Dev   bool                 `json:"r2_dev"`
		Domains []CloudflareR2Domain `json:"domains"`
	} `json:"public"`
	BackupTargets []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"backup_targets"`
}

// CloudflareR2List is GET /api/v1/cloudflare/r2/buckets.
type CloudflareR2List struct {
	Buckets []CloudflareR2Bucket `json:"buckets"`
	Sources map[string]string    `json:"sources"`
}

// CloudflareR2PublicRequest is the body of PUT /api/v1/cloudflare/r2/buckets/{name}/public.
type CloudflareR2PublicRequest struct {
	R2Dev  *bool               `json:"r2_dev,omitempty"`
	Domain *CloudflareR2Domain `json:"domain,omitempty"`
	DryRun bool                `json:"dry_run,omitempty"`
}

// CloudflareR2BackupTargetRequest is the body of POST /api/v1/cloudflare/r2/buckets/{name}/backup-target. The keys are write only.
type CloudflareR2BackupTargetRequest struct {
	Name            string `json:"name"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	EncryptDumps    *bool  `json:"encrypt_dumps,omitempty"`
	CreateBucket    bool   `json:"create_bucket,omitempty"`
	DryRun          bool   `json:"dry_run,omitempty"`
}

// ListCloudflareR2Buckets calls GET /api/v1/cloudflare/r2/buckets.
func (c *Client) ListCloudflareR2Buckets(ctx context.Context) (CloudflareR2List, error) {
	// ref: ebeadb2ebc25
	return getJSON[CloudflareR2List](ctx, c, "/api/v1/cloudflare/r2/buckets")
}

// CreateCloudflareR2Bucket calls POST /api/v1/cloudflare/r2/buckets.
func (c *Client) CreateCloudflareR2Bucket(ctx context.Context, name, location, storageClass string, dryRun bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"name": name, "location": location, "storage_class": storageClass, "dry_run": dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/r2/buckets", body, &out)
	return out, err
}

// DeleteCloudflareR2Bucket calls DELETE /api/v1/cloudflare/r2/buckets/{name}.
func (c *Client) DeleteCloudflareR2Bucket(ctx context.Context, name string, force, dryRun bool) (map[string]any, error) {
	v := url.Values{}
	if force {
		v.Set("force", "true")
	}
	if dryRun {
		v.Set("dry_run", "true")
	}
	p := "/api/v1/cloudflare/r2/buckets/" + url.PathEscape(name)
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	var out map[string]any
	err := c.do(ctx, http.MethodDelete, p, nil, &out)
	return out, err
}

// SetCloudflareR2Public calls PUT /api/v1/cloudflare/r2/buckets/{name}/public.
func (c *Client) SetCloudflareR2Public(ctx context.Context, name string, req CloudflareR2PublicRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPut, "/api/v1/cloudflare/r2/buckets/"+url.PathEscape(name)+"/public", req, &out)
	return out, err
}

// CreateCloudflareR2BackupTarget calls POST /api/v1/cloudflare/r2/buckets/{name}/backup-target.
func (c *Client) CreateCloudflareR2BackupTarget(ctx context.Context, name string, req CloudflareR2BackupTargetRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/r2/buckets/"+url.PathEscape(name)+"/backup-target", req, &out)
	return out, err
}

// CreateCloudflareR2StorageDestination calls POST /api/v1/cloudflare/r2/buckets/{name}/storage-destination.
func (c *Client) CreateCloudflareR2StorageDestination(ctx context.Context, name string, req CloudflareR2BackupTargetRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/r2/buckets/"+url.PathEscape(name)+"/storage-destination", req, &out)
	return out, err
}
