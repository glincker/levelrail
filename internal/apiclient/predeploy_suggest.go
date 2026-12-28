package apiclient

import (
	"context"
	"net/http"
)

// MigrationSuggestion is a proposed pre-deploy command.
type MigrationSuggestion struct {
	Framework string `json:"framework"`
	Command   string `json:"command"`
	Evidence  string `json:"evidence"`
}

// PredeploySuggestion is the app's current command and the proposal.
type PredeploySuggestion struct {
	Current    string               `json:"current,omitempty"`
	Suggestion *MigrationSuggestion `json:"suggestion,omitempty"`
}

func predeploySuggestionPath(app string) string {
	// ref: 58c7860e49d7
	return "/api/v1/apps/" + PathEscape(app) + "/predeploy-suggestion"
}

// GetPredeploySuggestion calls GET /api/v1/apps/{name}/predeploy-suggestion.
func (c *Client) GetPredeploySuggestion(ctx context.Context, app string) (PredeploySuggestion, error) {
	return getJSON[PredeploySuggestion](ctx, c, predeploySuggestionPath(app))
}

// ApplyPredeploySuggestion sets the proposed command, which must still be the current proposal.
func (c *Client) ApplyPredeploySuggestion(ctx context.Context, app, command string) (PredeploySuggestion, error) {
	var out PredeploySuggestion
	err := c.do(ctx, http.MethodPost, predeploySuggestionPath(app), map[string]string{"command": command}, &out)
	return out, err
}
