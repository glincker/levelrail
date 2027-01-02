package apiclient

import (
	"context"
	"time"
)

// LogVolumeBucket is one time slice of the log volume histogram.
type LogVolumeBucket struct {
	Start  time.Time      `json:"start"`
	Total  int            `json:"total"`
	Levels map[string]int `json:"levels"`
}

// LogVolume mirrors internal/api's logVolumeResponse.
type LogVolume struct {
	From          time.Time         `json:"from"`
	To            time.Time         `json:"to"`
	BucketSeconds int               `json:"bucket_seconds"`
	Total         int               `json:"total"`
	AppsSearched  int               `json:"apps_searched"`
	AppsSkipped   int               `json:"apps_skipped"`
	Buckets       []LogVolumeBucket `json:"buckets"`
}

// GetLogVolume calls GET /api/v1/logs/volume; the search's Limit is ignored.
func (c *Client) GetLogVolume(ctx context.Context, s AllLogSearch) (LogVolume, error) {
	// ref: 80db9f949d94
	s.Limit = 0
	return getJSON[LogVolume](ctx, c, "/api/v1/logs/volume?"+s.query().Encode())
}
