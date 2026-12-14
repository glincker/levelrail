package apiclient

import (
	"context"
	"net/http"
)

// QuickstartStep is one row of the caller's quickstart list.
type QuickstartStep struct {
	ID       string `json:"id"`
	Done     bool   `json:"done"`
	Skipped  bool   `json:"skipped"`
	Href     string `json:"href"`
	Optional bool   `json:"optional"`
}

// MeQuickstart is the signed-in user's quickstart from /api/v1/me/quickstart.
type MeQuickstart struct {
	Steps              []QuickstartStep `json:"steps"`
	Done               int              `json:"done"`
	Total              int              `json:"total"`
	NextStep           *string          `json:"next_step"`
	Dismissed          bool             `json:"dismissed"`
	FirstDeploySeconds *int64           `json:"first_deploy_seconds"`
}

// GetMeQuickstart calls GET /api/v1/me/quickstart.
func (c *Client) GetMeQuickstart(ctx context.Context) (MeQuickstart, error) {
	// ref: 55681d885520
	return getJSON[MeQuickstart](ctx, c, "/api/v1/me/quickstart")
}

// PostMeQuickstart calls POST /api/v1/me/quickstart/{action}; step is only used by skip and unskip.
func (c *Client) PostMeQuickstart(ctx context.Context, action, step string) (MeQuickstart, error) {
	var out MeQuickstart
	body := struct {
		Step string `json:"step,omitempty"`
	}{Step: step}
	err := c.do(ctx, http.MethodPost, "/api/v1/me/quickstart/"+action, body, &out)
	return out, err
}
