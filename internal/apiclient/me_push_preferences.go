package apiclient

import (
	"context"
	"net/http"
)

const mePushPreferencesPath = "/api/v1/me/preferences/push"

// PushPreferences is what the caller wants browser pushes about.
type PushPreferences struct {
	MutedProjects []string `json:"muted_projects"`
	MinSeverity   string   `json:"min_severity"`
	MutedEvents   []string `json:"muted_events,omitempty"`
}

// GetPushPreferences calls GET /api/v1/me/preferences/push.
func (c *Client) GetPushPreferences(ctx context.Context) (PushPreferences, error) {
	// ref: 593c8abe2655
	return getJSON[PushPreferences](ctx, c, mePushPreferencesPath)
}

// SetPushPreferences calls PUT /api/v1/me/preferences/push.
func (c *Client) SetPushPreferences(ctx context.Context, prefs PushPreferences) (PushPreferences, error) {
	var out PushPreferences
	err := c.do(ctx, http.MethodPut, mePushPreferencesPath, prefs, &out)
	return out, err
}
