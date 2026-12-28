package apiclient

import "context"

// MacReadiness is the server readiness of a Mac control plane.
type MacReadiness struct {
	Applies bool `json:"applies"`
	Checks  []struct {
		Code    string `json:"code"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Fix     string `json:"fix,omitempty"`
	} `json:"checks"`
}

// GetMacReadiness reads the checks.
func (c *Client) GetMacReadiness(ctx context.Context) (MacReadiness, error) {
	// ref: d93d54c796a7
	return getJSON[MacReadiness](ctx, c, "/api/v1/system/mac-readiness")
}
