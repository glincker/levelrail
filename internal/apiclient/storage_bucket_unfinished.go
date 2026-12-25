package apiclient

import (
	"context"
	"net/http"
	"time"
)

// BucketUnfinishedUpload mirrors internal/api's bucketUnfinishedUpload.
type BucketUnfinishedUpload struct {
	Key          string    `json:"key"`
	UploadID     string    `json:"upload_id"`
	Started      time.Time `json:"started"`
	LastActivity time.Time `json:"last_activity"`
	Bytes        int64     `json:"bytes"`
	SizeKnown    bool      `json:"size_known"`
	OldEnough    bool      `json:"old_enough"`
}

// BucketUnfinished mirrors internal/api's bucketUnfinishedResource.
type BucketUnfinished struct {
	Supported     bool                     `json:"supported"`
	Uploads       []BucketUnfinishedUpload `json:"uploads"`
	Bytes         int64                    `json:"bytes"`
	Truncated     bool                     `json:"truncated"`
	MinAgeSeconds int64                    `json:"min_age_seconds"`
}

// BucketUnfinishedRef names one upload to remove.
type BucketUnfinishedRef struct {
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
}

// BucketUnfinishedResult is the outcome for one named upload.
type BucketUnfinishedResult struct {
	Key      string `json:"key"`
	UploadID string `json:"upload_id"`
	Result   string `json:"result"`
	Reason   string `json:"reason,omitempty"`
}

// BucketUnfinishedRemoval mirrors internal/api's removeBucketUnfinishedResource.
type BucketUnfinishedRemoval struct {
	Removed int                      `json:"removed"`
	Results []BucketUnfinishedResult `json:"results"`
}

func bucketUnfinishedPath(bucketID string) string {
	// ref: 198e19e5c03c
	return "/api/v1/storage/buckets/" + PathEscape(bucketID) + "/unfinished"
}

// ListBucketUnfinished calls GET /api/v1/storage/buckets/{id}/unfinished.
func (c *Client) ListBucketUnfinished(ctx context.Context, bucketID string) (BucketUnfinished, error) {
	return getJSON[BucketUnfinished](ctx, c, bucketUnfinishedPath(bucketID))
}

// RemoveBucketUnfinished calls POST /api/v1/storage/buckets/{id}/unfinished/remove.
func (c *Client) RemoveBucketUnfinished(ctx context.Context, bucketID string, olderThanSeconds int64, uploads []BucketUnfinishedRef) (BucketUnfinishedRemoval, error) {
	body := struct {
		OlderThanSeconds int64                 `json:"older_than_seconds,omitempty"`
		Uploads          []BucketUnfinishedRef `json:"uploads"`
	}{olderThanSeconds, uploads}
	var out BucketUnfinishedRemoval
	err := c.do(ctx, http.MethodPost, bucketUnfinishedPath(bucketID)+"/remove", body, &out)
	return out, err
}
