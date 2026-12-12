package apiclient

import (
	"context"
	"net/http"
)

// EnvironmentLadderResult mirrors internal/api's environmentLadderResult.
type EnvironmentLadderResult struct {
	Created  []EnvironmentResource `json:"created"`
	Existing []EnvironmentResource `json:"existing"`
}

// CreateEnvironmentLadder calls POST /api/v1/projects/{id}/environments/ladder.
func (c *Client) CreateEnvironmentLadder(ctx context.Context, projectID string) (EnvironmentLadderResult, error) {
	// ref: 7d924fa0baf4
	var out EnvironmentLadderResult
	err := c.do(ctx, http.MethodPost, environmentsCollectionPath(projectID)+"/ladder", struct{}{}, &out)
	return out, err
}
