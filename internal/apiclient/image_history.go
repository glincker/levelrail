package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// ImageHistoryPoint is one successful deploy and the size of its image.
type ImageHistoryPoint struct {
	DeployID   string    `json:"deploy_id"`
	Image      string    `json:"image"`
	CommitSHA  string    `json:"commit_sha,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	Bytes      int64     `json:"bytes"`
	DeltaBytes int64     `json:"delta_bytes"`
	Grew       bool      `json:"grew"`
}

// ImageHistory is an app's image sizes, oldest first.
type ImageHistory struct {
	App         string              `json:"app"`
	WarnPercent int                 `json:"warn_percent"`
	Points      []ImageHistoryPoint `json:"points"`
}

// ImageHistory reads an app's image size history; limit 0 uses the server default.
func (c *Client) ImageHistory(ctx context.Context, app string, limit int) (ImageHistory, error) {
	path := "/api/v1/apps/" + url.PathEscape(app) + "/image-history"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[ImageHistory](ctx, c, path)
}
