package apiclient

import (
	"context"
	"strconv"
)

// FleetAutoscale is the response of GET /api/v1/apps-autoscale.
type FleetAutoscale struct {
	Apps map[string]AppAutoscale `json:"apps"`
}

// FleetFeatureFlags is the response of GET /api/v1/apps-feature-flags.
type FleetFeatureFlags struct {
	Apps map[string][]FeatureFlagResource `json:"apps"`
}

// FleetFormSubmission is one stored post with the app and form it came from.
type FleetFormSubmission struct {
	FormSubmission
	App  string `json:"app"`
	Form string `json:"form"`
}

// FleetFormSubmissions is the response of GET /api/v1/apps-form-submissions.
// Denied means some readable app has entries the caller may not see.
type FleetFormSubmissions struct {
	Submissions []FleetFormSubmission `json:"submissions"`
	Denied      bool                  `json:"denied"`
	// Unreadable lists apps with an entry that was skipped because it could not be read.
	Unreadable []string `json:"unreadable,omitempty"`
}

// FleetAutoscale returns the autoscale status of every app the caller can read.
func (c *Client) FleetAutoscale(ctx context.Context) (FleetAutoscale, error) {
	// ref: 5b44e7d12b52
	return getJSON[FleetAutoscale](ctx, c, "/api/v1/apps-autoscale")
}

// FleetFeatureFlags returns the feature flags of every app the caller can read.
func (c *Client) FleetFeatureFlags(ctx context.Context) (FleetFeatureFlags, error) {
	return getJSON[FleetFeatureFlags](ctx, c, "/api/v1/apps-feature-flags")
}

// FleetFormSubmissions returns the newest non-spam submissions across apps;
// limit 0 takes the server's maximum.
func (c *Client) FleetFormSubmissions(ctx context.Context, limit int) (FleetFormSubmissions, error) {
	path := "/api/v1/apps-form-submissions"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[FleetFormSubmissions](ctx, c, path)
}
