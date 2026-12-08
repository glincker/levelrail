package apiclient

import (
	"context"
	"net/http"
)

// RetentionPreviewRequest proposes retention counts; nil keeps the saved one.
type RetentionPreviewRequest struct {
	RetainDaily   *int `json:"retain_daily,omitempty"`
	RetainWeekly  *int `json:"retain_weekly,omitempty"`
	RetainMonthly *int `json:"retain_monthly,omitempty"`
}

// RetentionPreviewItem is one backup and what the next prune would do with it.
type RetentionPreviewItem struct {
	ID        string   `json:"id"`
	At        string   `json:"at"`
	SizeBytes int64    `json:"size_bytes"`
	Action    string   `json:"action"`
	Reasons   []string `json:"reasons,omitempty"`
}

// RetentionPreview mirrors internal/api's retentionPreviewResource.
type RetentionPreview struct {
	ServiceName   string                 `json:"service_name"`
	VolumeName    string                 `json:"volume_name"`
	RetainDaily   int                    `json:"retain_daily"`
	RetainWeekly  int                    `json:"retain_weekly"`
	RetainMonthly int                    `json:"retain_monthly"`
	Active        bool                   `json:"active"`
	DeleteCount   int                    `json:"delete_count"`
	KeepCount     int                    `json:"keep_count"`
	FreedBytes    int64                  `json:"freed_bytes"`
	Items         []RetentionPreviewItem `json:"items"`
}

// PreviewVolumeRetention calls POST .../volumes/{volume}/backup-policy/preview.
func (c *Client) PreviewVolumeRetention(ctx context.Context, name, volume string, req RetentionPreviewRequest) (RetentionPreview, error) {
	// ref: 3821373e2592
	var out RetentionPreview
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/volumes/"+PathEscape(volume)+"/backup-policy/preview", req, &out)
	return out, err
}
