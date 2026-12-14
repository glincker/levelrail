package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// ImageAppUse says how an app relates to one image.
type ImageAppUse struct {
	App       string    `json:"app"`
	Role      string    `json:"role"`
	DeployID  string    `json:"deploy_id,omitempty"`
	Source    string    `json:"source,omitempty"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	At        time.Time `json:"at,omitempty"`
}

// ImageEntry is one image on a node with its owners and retention status.
type ImageEntry struct {
	ID            string        `json:"id"`
	Digest        string        `json:"digest,omitempty"`
	Tags          []string      `json:"tags"`
	SizeBytes     int64         `json:"size_bytes"`
	SharedBytes   int64         `json:"shared_bytes"`
	Containers    int64         `json:"containers"`
	CreatedAt     time.Time     `json:"created_at"`
	Apps          []ImageAppUse `json:"apps"`
	Protected     bool          `json:"protected"`
	ProtectReason string        `json:"protect_reason,omitempty"`

	Unmanaged       bool   `json:"unmanaged"`
	InUse           bool   `json:"in_use"`
	Removable       bool   `json:"removable"`
	RemovableReason string `json:"removable_reason,omitempty"`
	BlockedReason   string `json:"blocked_reason,omitempty"`
}

// ImageRetention is the retention policy in effect.
type ImageRetention struct {
	KeepPerApp int `json:"keep_per_app"`
	MinAgeHrs  int `json:"min_age_hours"`
}

// ImageTotals summarizes an inventory.
type ImageTotals struct {
	Count        int   `json:"count"`
	SizeBytes    int64 `json:"size_bytes"`
	ReclaimBytes int64 `json:"reclaimable_bytes"`
	// ReclaimMaxBytes is the upper estimate when removed images share layers; ReclaimExact says the range is a single value.
	ReclaimMaxBytes int64 `json:"reclaimable_max_bytes"`
	ReclaimExact    bool  `json:"reclaimable_exact"`
	ProtectedCount  int   `json:"protected_count"`

	UnmanagedUnusedCount int   `json:"unmanaged_unused_count"`
	UnmanagedUnusedBytes int64 `json:"unmanaged_unused_bytes"`
	AppImages            int   `json:"app_images"`
	OtherImages          int   `json:"other_images"`
}

// ImageSignatureStatus is the signature verification setup.
type ImageSignatureStatus struct {
	Mode       string `json:"mode"`
	Configured bool   `json:"configured"`
}

// ImageListResource is GET /api/v1/images.
type ImageListResource struct {
	Node       string               `json:"node"`
	Images     []ImageEntry         `json:"images"`
	Totals     ImageTotals          `json:"totals"`
	Retention  ImageRetention       `json:"retention"`
	Signatures ImageSignatureStatus `json:"signatures"`
}

// ImageLayer is one layer of an image.
type ImageLayer struct {
	ID        string    `json:"id"`
	CreatedBy string    `json:"created_by"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// ImageLayersResource is GET /api/v1/images/layers.
type ImageLayersResource struct {
	Layers    []ImageLayer `json:"layers"`
	SizeBytes int64        `json:"size_bytes"`
}

// ImageGCRequest is the body of POST /api/v1/images/gc.
type ImageGCRequest struct {
	Node       string `json:"node,omitempty"`
	KeepPerApp *int   `json:"keep_per_app,omitempty"`
	MinAgeHrs  *int   `json:"min_age_hours,omitempty"`
	DryRun     bool   `json:"dry_run"`
}

// ImageGCFailure is one image retention could not remove.
type ImageGCFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// ImageGCResource is the result of POST /api/v1/images/gc.
type ImageGCResource struct {
	DryRun         bool             `json:"dry_run"`
	Candidates     []ImageEntry     `json:"candidates"`
	Removed        []string         `json:"removed"`
	Failed         []ImageGCFailure `json:"failed"`
	ReclaimedBytes int64            `json:"reclaimed_bytes"`
	// ReclaimMaxBytes and ReclaimExact describe a dry run's estimate.
	ReclaimMaxBytes int64          `json:"reclaim_max_bytes"`
	ReclaimExact    bool           `json:"reclaim_exact"`
	Retention       ImageRetention `json:"retention"`
	// Skipped lists images kept by a protected tag rule.
	Skipped []ImageGCSkipped `json:"skipped"`
}

// ImageGCSkipped is an image a protected tag rule kept out of the plan.
type ImageGCSkipped struct {
	ID     string   `json:"id"`
	Tags   []string `json:"tags"`
	Reason string   `json:"reason"`
}

// ImageProtectedTag is one protected tag rule: a tag glob in a scope (global, app:<name> or repo:<glob>).
type ImageProtectedTag struct {
	Scope   string `json:"scope"`
	Pattern string `json:"pattern"`
}

// ImageProtectedTagsResource is the rule list of /api/v1/images/protected-tags.
type ImageProtectedTagsResource struct {
	Rules []ImageProtectedTag `json:"rules"`
}

// ListImageProtectedTags calls GET /api/v1/images/protected-tags.
func (c *Client) ListImageProtectedTags(ctx context.Context) (ImageProtectedTagsResource, error) {
	return getJSON[ImageProtectedTagsResource](ctx, c, "/api/v1/images/protected-tags")
}

// AddImageProtectedTag calls POST /api/v1/images/protected-tags.
func (c *Client) AddImageProtectedTag(ctx context.Context, req ImageProtectedTag) (ImageProtectedTagsResource, error) {
	var out ImageProtectedTagsResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/protected-tags", req, &out)
	return out, err
}

// RemoveImageProtectedTag calls DELETE /api/v1/images/protected-tags.
func (c *Client) RemoveImageProtectedTag(ctx context.Context, req ImageProtectedTag) (ImageProtectedTagsResource, error) {
	var out ImageProtectedTagsResource
	q := url.Values{"scope": {req.Scope}, "pattern": {req.Pattern}}
	err := c.do(ctx, http.MethodDelete, "/api/v1/images/protected-tags?"+q.Encode(), nil, &out)
	return out, err
}

// ImageVerifyRequest is the body of POST /api/v1/images/verify.
type ImageVerifyRequest struct {
	Node string `json:"node,omitempty"`
	ID   string `json:"id,omitempty"`
	Ref  string `json:"ref,omitempty"`
}

// ImageVerifyResource is the result of a signature check.
type ImageVerifyResource struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// ImageSignaturePolicyRequest is the optional body of POST /api/v1/images/signature-policy/validate.
type ImageSignaturePolicyRequest struct {
	Ref string `json:"ref,omitempty"`
}

// ImageSignatureIssue is one problem the signature policy check found.
type ImageSignatureIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ImageSignaturePolicyResource is the result of validating the signature policy.
type ImageSignaturePolicyResource struct {
	Mode           string                `json:"mode"`
	RequestedMode  string                `json:"requested_mode"`
	KeyConfigured  bool                  `json:"key_configured"`
	KeyFingerprint string                `json:"key_fingerprint,omitempty"`
	OK             bool                  `json:"ok"`
	Issues         []ImageSignatureIssue `json:"issues"`
	Sample         *ImageVerifyResource  `json:"sample,omitempty"`
}

// ValidateImageSignaturePolicy calls POST /api/v1/images/signature-policy/validate.
func (c *Client) ValidateImageSignaturePolicy(ctx context.Context, req ImageSignaturePolicyRequest) (ImageSignaturePolicyResource, error) {
	var out ImageSignaturePolicyResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/signature-policy/validate", req, &out)
	return out, err
}

// ListImages calls GET /api/v1/images. keepPerApp < 0 keeps the server default.
func (c *Client) ListImages(ctx context.Context, node string, keepPerApp int) (ImageListResource, error) {
	q := url.Values{}
	if node != "" {
		q.Set("node", node)
	}
	if keepPerApp >= 0 {
		q.Set("keep_per_app", strconv.Itoa(keepPerApp))
	}
	return getJSON[ImageListResource](ctx, c, "/api/v1/images?"+q.Encode())
}

// GetImageLayers calls GET /api/v1/images/layers.
func (c *Client) GetImageLayers(ctx context.Context, node, id string) (ImageLayersResource, error) {
	q := url.Values{"id": {id}}
	if node != "" {
		q.Set("node", node)
	}
	return getJSON[ImageLayersResource](ctx, c, "/api/v1/images/layers?"+q.Encode())
}

// RunImageGC calls POST /api/v1/images/gc.
func (c *Client) RunImageGC(ctx context.Context, req ImageGCRequest) (ImageGCResource, error) {
	var out ImageGCResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/gc", req, &out)
	return out, err
}

// VerifyImage calls POST /api/v1/images/verify.
func (c *Client) VerifyImage(ctx context.Context, req ImageVerifyRequest) (ImageVerifyResource, error) {
	var out ImageVerifyResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/verify", req, &out)
	return out, err
}

// ImageRemoveRequest is the body of POST /api/v1/images/remove.
type ImageRemoveRequest struct {
	Node                   string   `json:"node,omitempty"`
	IDs                    []string `json:"ids,omitempty"`
	DryRun                 bool     `json:"dry_run"`
	IncludeUnmanagedUnused bool     `json:"include_unmanaged_unused,omitempty"`
}

// ImageRemoveResource is the result of POST /api/v1/images/remove.
type ImageRemoveResource struct {
	DryRun         bool             `json:"dry_run"`
	Candidates     []ImageEntry     `json:"candidates"`
	Removed        []string         `json:"removed"`
	Failed         []ImageGCFailure `json:"failed"`
	ReclaimedBytes int64            `json:"reclaimed_bytes"`
}

// RemoveImages calls POST /api/v1/images/remove.
func (c *Client) RemoveImages(ctx context.Context, req ImageRemoveRequest) (ImageRemoveResource, error) {
	var out ImageRemoveResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/remove", req, &out)
	return out, err
}

// ImagePrepullResource is the result of POST /api/v1/images/prepull.
type ImagePrepullResource struct {
	Node   string `json:"node"`
	Ref    string `json:"ref"`
	Pulled bool   `json:"pulled"`
}

// PrepullImage calls POST /api/v1/images/prepull.
func (c *Client) PrepullImage(ctx context.Context, node, ref string) (ImagePrepullResource, error) {
	var out ImagePrepullResource
	err := c.do(ctx, http.MethodPost, "/api/v1/images/prepull", map[string]string{"node": node, "ref": ref}, &out)
	return out, err
}
