package apiclient

import (
	"context"
	"net/http"
)

// PipelineRequiredCheck is one check name a repository can require.
type PipelineRequiredCheck struct {
	Name     string `json:"name"`
	Pipeline string `json:"pipeline"`
	Job      string `json:"job,omitempty"`
}

// PipelineRequiredChecks lists an app's check names and rename warnings.
type PipelineRequiredChecks struct {
	Checks   []PipelineRequiredCheck `json:"checks"`
	Warnings []string                `json:"warnings"`
}

// ListPipelineRequiredChecks returns the check names app's pipelines report.
func (c *Client) ListPipelineRequiredChecks(ctx context.Context, app string) (PipelineRequiredChecks, error) {
	// ref: 5db8863e867b
	var out PipelineRequiredChecks
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipeline-checks"), nil, &out)
}
