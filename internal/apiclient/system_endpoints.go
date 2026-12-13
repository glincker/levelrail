package apiclient

import "context"

// SystemEndpoint is one well known URL of the control plane.
type SystemEndpoint struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	Path   string `json:"path"`
	URL    string `json:"url"`
	Auth   string `json:"auth"`
	Use    string `json:"use"`
}

// GetSystemEndpoints calls GET /api/v1/system/endpoints.
func (c *Client) GetSystemEndpoints(ctx context.Context) ([]SystemEndpoint, error) {
	// ref: a2e0acac71c5
	out, err := getJSON[struct {
		Endpoints []SystemEndpoint `json:"endpoints"`
	}](ctx, c, "/api/v1/system/endpoints")
	return out.Endpoints, err
}
