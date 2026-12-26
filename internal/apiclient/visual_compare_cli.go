package apiclient

import (
	"context"
	"net/url"
	"time"
)

// VisualSide is one deploy's stored picture, or why it has none.
type VisualSide struct {
	DeployID   string     `json:"deploy_id,omitempty"`
	ImageURL   string     `json:"image_url,omitempty"`
	Path       string     `json:"path,omitempty"`
	Source     string     `json:"source,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	Width      int        `json:"width,omitempty"`
	Height     int        `json:"height,omitempty"`
	CapturedAt *time.Time `json:"captured_at,omitempty"`
}

// VisualArea is one changed region, as fractions or pixels as the server sends them.
type VisualArea struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// VisualCompare is the difference between the pictures of two deploys.
type VisualCompare struct {
	// State is ok, no_picture or not_comparable.
	State            string       `json:"state"`
	From             VisualSide   `json:"from"`
	To               VisualSide   `json:"to"`
	Changed          bool         `json:"changed"`
	ChangedPercent   float64      `json:"changed_percent"`
	MinChangePercent int          `json:"min_change_percent"`
	Areas            []VisualArea `json:"areas"`
}

// CompareDeployPictures compares two deploys' pictures; an empty to means the latest successful one.
func (c *Client) CompareDeployPictures(ctx context.Context, app, from, to string) (VisualCompare, error) {
	// ref: ec93b788e1f4
	q := url.Values{"from": {from}}
	if to != "" {
		q.Set("to", to)
	}
	return getJSON[VisualCompare](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/deploys/visual-compare?"+q.Encode())
}
