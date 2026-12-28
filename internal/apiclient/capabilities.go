package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// ClientVersionHeader is what a native client sends so the server can refuse a too-old one.
const ClientVersionHeader = "X-Levelrail-Client-Version"

// ErrNoCapabilities means the server predates the capabilities call.
var ErrNoCapabilities = errors.New("this server is too old to report its capabilities: update the server")

// ClientCapabilities mirrors internal/api's clientCapabilitiesResource.
type ClientCapabilities struct {
	Version       string   `json:"version"`
	APIVersion    string   `json:"api_version"`
	MinimumClient string   `json:"minimum_client"`
	Features      []string `json:"features"`
}

// ClientCapabilities calls GET /api/v1/client-capabilities.
func (c *Client) ClientCapabilities(ctx context.Context) (ClientCapabilities, error) {
	// ref: 19cd047dfaec
	out, err := getJSON[ClientCapabilities](ctx, c, "/api/v1/client-capabilities")
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return out, fmt.Errorf("%w: %w", ErrNoCapabilities, err)
	}
	return out, err
}
