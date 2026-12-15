package apiclient

import (
	"context"
	"net/http"
	"time"
)

// BucketLifecycleRule mirrors internal/api's bucketLifecycleRuleResource; the Last fields are read only.
type BucketLifecycleRule struct {
	ID              string     `json:"id,omitempty"`
	Prefix          string     `json:"prefix"`
	ExpireAfterDays int        `json:"expire_after_days"`
	Enabled         bool       `json:"enabled"`
	LastDeleted     int64      `json:"last_deleted,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	LastRanAt       *time.Time `json:"last_ran_at,omitempty"`
}

// BucketLifecycle is the rule list of one bucket.
type BucketLifecycle struct {
	Rules    []BucketLifecycleRule `json:"rules"`
	MaxRules int                   `json:"max_rules,omitempty"`
}

// BucketLifecycleMatch is one object a dry run would delete.
type BucketLifecycleMatch struct {
	RuleID       string    `json:"rule_id"`
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
}

// BucketLifecycleDryRun mirrors internal/api's bucketLifecycleDryRunResource.
type BucketLifecycleDryRun struct {
	Matches   []BucketLifecycleMatch `json:"matches"`
	Truncated bool                   `json:"truncated"`
	Cap       int                    `json:"cap"`
}

func bucketLifecyclePath(bucketID string) string {
	// ref: 59f751849a76
	return "/api/v1/storage/buckets/" + PathEscape(bucketID) + "/lifecycle"
}

// GetBucketLifecycle calls GET /api/v1/storage/buckets/{id}/lifecycle.
func (c *Client) GetBucketLifecycle(ctx context.Context, bucketID string) (BucketLifecycle, error) {
	return getJSON[BucketLifecycle](ctx, c, bucketLifecyclePath(bucketID))
}

// SetBucketLifecycle calls PUT /api/v1/storage/buckets/{id}/lifecycle and replaces the whole list.
func (c *Client) SetBucketLifecycle(ctx context.Context, bucketID string, rules []BucketLifecycleRule) (BucketLifecycle, error) {
	var out BucketLifecycle
	err := c.do(ctx, http.MethodPut, bucketLifecyclePath(bucketID), BucketLifecycle{Rules: rules}, &out)
	return out, err
}

// DryRunBucketLifecycle calls POST /api/v1/storage/buckets/{id}/lifecycle/dry-run.
func (c *Client) DryRunBucketLifecycle(ctx context.Context, bucketID string) (BucketLifecycleDryRun, error) {
	var out BucketLifecycleDryRun
	err := c.do(ctx, http.MethodPost, bucketLifecyclePath(bucketID)+"/dry-run", nil, &out)
	return out, err
}
