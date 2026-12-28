package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// GitBuildInputs are the build arguments and build secret names of a connected repository.
type GitBuildInputs struct {
	Args    map[string]string `json:"args"`
	Secrets []string          `json:"secret_names"`
}

func gitBuildArgsPath(app string) string {
	// ref: 0c0b25cd36ff
	return "/api/v1/apps/" + url.PathEscape(app) + "/git-source/build-args"
}

// GetGitBuildInputs reads them.
func (c *Client) GetGitBuildInputs(ctx context.Context, app string) (GitBuildInputs, error) {
	return getJSON[GitBuildInputs](ctx, c, gitBuildArgsPath(app))
}

// SetGitBuildInputs replaces them.
func (c *Client) SetGitBuildInputs(ctx context.Context, app string, in GitBuildInputs) (GitBuildInputs, error) {
	var out GitBuildInputs
	err := c.do(ctx, http.MethodPut, gitBuildArgsPath(app), in, &out)
	return out, err
}
