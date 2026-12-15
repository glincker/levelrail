package apiclient

import (
	"context"
	"net/http"
)

// DetectFrameworkResource mirrors internal/api's detectFrameworkResponse.
type DetectFrameworkResource struct {
	Provider      string `json:"provider,omitempty"`
	FrameworkName string `json:"framework_name,omitempty"`
	Detected      bool   `json:"detected"`
	FrameworkID   string `json:"framework_id,omitempty"`
	Port          int    `json:"port,omitempty"`
	PortSource    string `json:"port_source,omitempty"`
}

// RepoBranchesResource mirrors internal/api's gitBranchesResponse.
type RepoBranchesResource struct {
	Branches []string `json:"branches"`
}

type repoRequest struct {
	RepoURL string `json:"repo_url"`
	Ref     string `json:"ref,omitempty"`
}

// DetectFramework calls POST /api/v1/build/detect.
func (c *Client) DetectFramework(ctx context.Context, repoURL, ref string) (DetectFrameworkResource, error) {
	var out DetectFrameworkResource
	err := c.do(ctx, http.MethodPost, "/api/v1/build/detect", repoRequest{RepoURL: repoURL, Ref: ref}, &out)
	return out, err
}

// ListRepoBranches calls the repo branch listing route (POST under /api/v1/git).
func (c *Client) ListRepoBranches(ctx context.Context, repoURL string) (RepoBranchesResource, error) {
	var out RepoBranchesResource
	err := c.do(ctx, http.MethodPost, "/api/v1/git/branches", repoRequest{RepoURL: repoURL}, &out)
	return out, err
}

// ListRestores calls GET /api/v1/databases/{name}/restores.
func (c *Client) ListRestores(ctx context.Context, name string) ([]RestoreHistoryResource, error) {
	return getJSON[[]RestoreHistoryResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/restores")
}

// ListVolumeRestores calls GET /api/v1/apps/{name}/volumes/{volume}/restores.
func (c *Client) ListVolumeRestores(ctx context.Context, name, volume string) ([]RestoreHistoryResource, error) {
	return getJSON[[]RestoreHistoryResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/volumes/"+PathEscape(volume)+"/restores")
}

// ListPITRRestores calls GET /api/v1/databases/{name}/pitr-restores.
func (c *Client) ListPITRRestores(ctx context.Context, name string) ([]PITRRestoreHistoryResource, error) {
	return getJSON[[]PITRRestoreHistoryResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/pitr-restores")
}

// RestoreVerificationResource mirrors internal/api's restoreVerificationResource.
type RestoreVerificationResource struct {
	RestoreID     string `json:"restore_id"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	ChecksumState string `json:"checksum_state"`
	TableCount    int64  `json:"table_count"`
	RowEstimate   int64  `json:"row_estimate"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

// GetRestoreVerification calls GET /api/v1/databases/{name}/restores/{restoreId}/verification.
func (c *Client) GetRestoreVerification(ctx context.Context, name, restoreID string) (RestoreVerificationResource, error) {
	return getJSON[RestoreVerificationResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/restores/"+PathEscape(restoreID)+"/verification")
}

// VolumeRestoreVerificationResource mirrors internal/api's volumeRestoreVerificationResource.
type VolumeRestoreVerificationResource struct {
	RestoreID     string `json:"restore_id"`
	Kind          string `json:"kind"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	ChecksumState string `json:"checksum_state"`
	FileCount     int64  `json:"file_count"`
	TotalBytes    int64  `json:"total_bytes"`
	NotInspected  bool   `json:"not_inspected"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}

// GetVolumeRestoreVerification calls GET /api/v1/apps/{name}/volumes/{volume}/restores/{restoreId}/verification.
func (c *Client) GetVolumeRestoreVerification(ctx context.Context, app, volume, restoreID string) (VolumeRestoreVerificationResource, error) {
	return getJSON[VolumeRestoreVerificationResource](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/volumes/"+PathEscape(volume)+"/restores/"+PathEscape(restoreID)+"/verification")
}

// RestoreVerifyAccepted mirrors internal/api's restoreVerifyAccepted.
type RestoreVerifyAccepted struct {
	RestoreID string `json:"restore_id"`
}

// VerifyRestore calls POST /api/v1/databases/{name}/restores/{restoreId}/verify.
func (c *Client) VerifyRestore(ctx context.Context, name, restoreID string) (RestoreVerifyAccepted, error) {
	var out RestoreVerifyAccepted
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restores/"+PathEscape(restoreID)+"/verify", nil, &out)
	return out, err
}
