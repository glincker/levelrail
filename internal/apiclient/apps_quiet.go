package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// QuietApp is an app with no recent deploy: status "quiet" (no traffic) or
// "unknown" (its traffic cannot be observed).
type QuietApp struct {
	Name         string `json:"name"`
	Status       string `json:"status"`
	Reason       string `json:"reason,omitempty"`
	LastDeployAt string `json:"last_deploy_at,omitempty"`
}

// QuietApps is the response of GET /api/v1/apps-quiet.
type QuietApps struct {
	Days      int        `json:"days"`
	Apps      []QuietApp `json:"apps"`
	Truncated bool       `json:"truncated"`
}

// QuietApps calls GET /api/v1/apps-quiet; days 0 takes the server's setting.
func (c *Client) QuietApps(ctx context.Context, days int) (QuietApps, error) {
	path := "/api/v1/apps-quiet"
	if days > 0 {
		path += "?" + url.Values{"days": {strconv.Itoa(days)}}.Encode()
	}
	return getJSON[QuietApps](ctx, c, path)
}
