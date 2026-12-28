package apiclient

import "context"

// ProviderStatus is one connected provider's announced state.
type ProviderStatus struct {
	Provider    string `json:"provider"`
	Indicator   string `json:"indicator"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Degraded    bool   `json:"degraded"`
}

// ProviderStatuses matches internal/api's providerStatusListResource.
type ProviderStatuses struct {
	Enabled   bool             `json:"enabled"`
	Providers []ProviderStatus `json:"providers"`
}

// GetProviderStatus reads the connected providers' public status.
func (c *Client) GetProviderStatus(ctx context.Context) (ProviderStatuses, error) {
	// ref: 7eab43e083c4
	return getJSON[ProviderStatuses](ctx, c, "/api/v1/provider-status")
}
