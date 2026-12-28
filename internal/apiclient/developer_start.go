package apiclient

import "context"

// DeveloperStartResource is GET /api/v1/me/developer-start.
type DeveloperStartResource struct {
	Steps []struct {
		ID      string `json:"id"`
		Done    bool   `json:"done"`
		Command string `json:"command,omitempty"`
	} `json:"steps"`
	Apps []struct {
		Name string `json:"name"`
		URL  string `json:"url,omitempty"`
	} `json:"apps"`
	AppsTotal int    `json:"apps_total"`
	NextStep  string `json:"next_step,omitempty"`
}

// GetDeveloperStart calls GET /api/v1/me/developer-start.
func (c *Client) GetDeveloperStart(ctx context.Context) (DeveloperStartResource, error) {
	// ref: 99aa8d23bdf4
	return getJSON[DeveloperStartResource](ctx, c, "/api/v1/me/developer-start")
}
