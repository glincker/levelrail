package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ImageUpstreamEntry is one app's outside image and what its registry last said.
type ImageUpstreamEntry struct {
	App       string     `json:"app"`
	Image     string     `json:"image"`
	Source    string     `json:"source"`
	Digest    string     `json:"digest,omitempty"`
	State     string     `json:"state"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	KeptID    string     `json:"kept_id,omitempty"`
	CopyRef   string     `json:"copy_ref,omitempty"`
}

// ImageUpstreamReport is the upstream state of every visible outside image.
type ImageUpstreamReport struct {
	Images          []ImageUpstreamEntry `json:"images"`
	Total           int                  `json:"total"`
	Gone            int                  `json:"gone"`
	GoneWithoutCopy int                  `json:"gone_without_copy"`
	Checked         int                  `json:"checked"`
	Skipped         int                  `json:"skipped"`
	IntervalSeconds int                  `json:"interval_seconds"`
}

// ImageKeepRequest asks for copies of the images apps run.
type ImageKeepRequest struct {
	Apps       []string `json:"apps,omitempty"`
	All        bool     `json:"all,omitempty"`
	RegistryID string   `json:"registry_id,omitempty"`
	Namespace  string   `json:"namespace,omitempty"`
	DryRun     bool     `json:"dry_run,omitempty"`
	PlanHash   string   `json:"plan_hash,omitempty"`
}

// ImageKeepItem is one app's part of a copy plan or result.
type ImageKeepItem struct {
	App         string `json:"app"`
	Image       string `json:"image,omitempty"`
	Digest      string `json:"digest,omitempty"`
	Destination string `json:"destination,omitempty"`
	SizeBytes   int64  `json:"size_bytes,omitempty"`
	SizeKnown   bool   `json:"size_known"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
}

// ImageKeepResponse is a copy plan, or its result.
type ImageKeepResponse struct {
	// State is "running" or "done" for a started copy, empty for a plan.
	State      string          `json:"state,omitempty"`
	DryRun     bool            `json:"dry_run"`
	PlanHash   string          `json:"plan_hash"`
	Registry   string          `json:"registry"`
	Items      []ImageKeepItem `json:"items"`
	TotalBytes int64           `json:"total_bytes"`
	Kept       int             `json:"kept"`
	Failed     int             `json:"failed"`
	Warnings   []string        `json:"warnings"`
}

// KeptImage is one kept copy and the apps that need it.
type KeptImage struct {
	ID           string    `json:"id"`
	Source       string    `json:"source"`
	SourceDigest string    `json:"source_digest"`
	CopyRef      string    `json:"copy_ref"`
	RegistryID   string    `json:"registry_id,omitempty"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
	UsedBy       []string  `json:"used_by"`
	UsedByOthers bool      `json:"used_by_others"`
}

// KeptImageList is every visible kept copy.
type KeptImageList struct {
	Images []KeptImage `json:"images"`
}

// KeptImageRemoval is the plan or result of removing a kept copy.
type KeptImageRemoval struct {
	DryRun      bool      `json:"dry_run"`
	PlanHash    string    `json:"plan_hash"`
	Image       KeptImage `json:"image"`
	Blocked     bool      `json:"blocked"`
	Removed     bool      `json:"removed"`
	CopyRemains bool      `json:"copy_remains"`
}

// GetImageUpstream reads the stored upstream states.
func (c *Client) GetImageUpstream(ctx context.Context) (ImageUpstreamReport, error) {
	// ref: 758594d0ba66
	return getJSON[ImageUpstreamReport](ctx, c, "/api/v1/images/upstream")
}

// CheckImageUpstream asks the registries now, for apps or for every visible app.
func (c *Client) CheckImageUpstream(ctx context.Context, apps []string) (ImageUpstreamReport, error) {
	var out ImageUpstreamReport
	err := c.do(ctx, http.MethodPost, "/api/v1/images/upstream/check", map[string][]string{"apps": apps}, &out)
	return out, err
}

// KeepImages plans, or with a plan hash starts, the copies.
func (c *Client) KeepImages(ctx context.Context, req ImageKeepRequest) (ImageKeepResponse, error) {
	var out ImageKeepResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/images/keep", req, &out)
	return out, err
}

// GetImageKeepJob reads the caller's running or last copy.
func (c *Client) GetImageKeepJob(ctx context.Context) (ImageKeepResponse, error) {
	return getJSON[ImageKeepResponse](ctx, c, "/api/v1/images/keep/job")
}

// ListKeptImages lists the kept copies.
func (c *Client) ListKeptImages(ctx context.Context) (KeptImageList, error) {
	return getJSON[KeptImageList](ctx, c, "/api/v1/images/keep")
}

// RemoveKeptImage plans, or with planHash performs, the removal of one copy.
func (c *Client) RemoveKeptImage(ctx context.Context, id string, dryRun bool, planHash string) (KeptImageRemoval, error) {
	q := url.Values{}
	if dryRun {
		q.Set("dry_run", "true")
	}
	if planHash != "" {
		q.Set("plan_hash", planHash)
	}
	var out KeptImageRemoval
	err := c.do(ctx, http.MethodDelete, "/api/v1/images/keep/"+url.PathEscape(id)+"?"+q.Encode(), nil, &out)
	return out, err
}
