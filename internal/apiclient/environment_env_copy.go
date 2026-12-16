package apiclient

import (
	"context"
	"net/http"
)

// EnvironmentEnvCopyRequest is the body of POST .../environments/{id}/env/copy.
type EnvironmentEnvCopyRequest struct {
	FromEnvironmentID string   `json:"from_environment_id"`
	Keys              []string `json:"keys"`
	Overwrite         bool     `json:"overwrite,omitempty"`
	DryRun            bool     `json:"dry_run,omitempty"`
}

// EnvironmentEnvCopyResult is one key of a copy: add, overwrite or skip.
type EnvironmentEnvCopyResult struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Secret bool   `json:"secret"`
}

// EnvironmentEnvCopyResponse is the outcome of a copy or its dry run.
type EnvironmentEnvCopyResponse struct {
	FromEnvironmentID string                     `json:"from_environment_id"`
	EnvironmentID     string                     `json:"environment_id"`
	DryRun            bool                       `json:"dry_run"`
	Results           []EnvironmentEnvCopyResult `json:"results"`
}

// CopyEnvironmentEnv calls POST /api/v1/environments/{id}/env/copy.
func (c *Client) CopyEnvironmentEnv(ctx context.Context, id string, req EnvironmentEnvCopyRequest) (EnvironmentEnvCopyResponse, error) {
	// ref: c44f6b63b45b
	var out EnvironmentEnvCopyResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/environments/"+PathEscape(id)+"/env/copy", req, &out)
	return out, err
}
