package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CIRepo is a build only repository, or the hosted app it was converted to.
type CIRepo struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	RepoURL string `json:"repo_url,omitempty"`
	Branch  string `json:"branch,omitempty"`
}

const ciReposPath = "/api/v1/ci/repos"

// ListCIRepos calls GET /api/v1/ci/repos.
func (c *Client) ListCIRepos(ctx context.Context) ([]CIRepo, error) {
	// ref: 7fc64b886c7f
	var out []CIRepo
	return out, c.do(ctx, http.MethodGet, ciReposPath, nil, &out)
}

// CreateCIRepo calls POST /api/v1/ci/repos.
func (c *Client) CreateCIRepo(ctx context.Context, name string) (CIRepo, error) {
	var out CIRepo
	return out, c.do(ctx, http.MethodPost, ciReposPath, map[string]string{"name": name}, &out)
}

// DeleteCIRepo calls DELETE /api/v1/ci/repos/{name}.
func (c *Client) DeleteCIRepo(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, ciReposPath+"/"+url.PathEscape(name), nil, nil)
}

// ConvertCIRepo calls POST /api/v1/ci/repos/{name}/convert.
func (c *Client) ConvertCIRepo(ctx context.Context, name string, port int) (CIRepo, error) {
	var out CIRepo
	return out, c.do(ctx, http.MethodPost, ciReposPath+"/"+url.PathEscape(name)+"/convert", map[string]int{"port": port}, &out)
}
