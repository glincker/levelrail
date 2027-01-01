package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ProxyRepoFinding points at a file and line in a configuration repository.
type ProxyRepoFinding struct {
	File         string   `json:"file,omitempty"`
	Line         int      `json:"line,omitempty"`
	Message      string   `json:"message"`
	Snippet      []string `json:"snippet,omitempty"`
	SnippetStart int      `json:"snippet_start,omitempty"`
}

// ProxyRelease is one commit and the evidence gathered about it.
type ProxyRelease struct {
	ID        string             `json:"id"`
	Commit    string             `json:"commit"`
	Author    string             `json:"author"`
	Trigger   string             `json:"trigger"`
	State     string             `json:"state"`
	Verdict   string             `json:"verdict"`
	FileHash  string             `json:"file_hash"`
	Image     string             `json:"image"`
	Findings  []ProxyRepoFinding `json:"findings"`
	Output    string             `json:"output"`
	CreatedAt time.Time          `json:"created_at"`
}

// ProxyRepo is a connected proxy configuration repository.
type ProxyRepo struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	RepoURL       string        `json:"repo_url"`
	Branch        string        `json:"branch"`
	Path          string        `json:"path"`
	Engine        string        `json:"engine"`
	Target        string        `json:"target"`
	ConnectionID  string        `json:"connection_id"`
	Mode          string        `json:"mode"`
	Enabled       bool          `json:"enabled"`
	CreatedBy     string        `json:"created_by"`
	CreatedAt     time.Time     `json:"created_at"`
	LastCheckedAt *time.Time    `json:"last_checked_at,omitempty"`
	LastError     string        `json:"last_error"`
	LastCommit    string        `json:"last_commit"`
	Latest        *ProxyRelease `json:"latest,omitempty"`
}

// ProxyRepoRequest connects a repository.
type ProxyRepoRequest struct {
	Name         string `json:"name"`
	RepoURL      string `json:"repo_url"`
	Branch       string `json:"branch,omitempty"`
	Path         string `json:"path,omitempty"`
	Engine       string `json:"engine"`
	Target       string `json:"target,omitempty"`
	ConnectionID string `json:"connection_id,omitempty"`
}

const proxyReposPath = "/api/v1/proxy-repos"

func proxyRepoPath(name string) string { return proxyReposPath + "/" + url.PathEscape(name) }

// ListProxyRepos calls GET /api/v1/proxy-repos.
func (c *Client) ListProxyRepos(ctx context.Context) ([]ProxyRepo, error) {
	// ref: 81d233a21e0f
	var out []ProxyRepo
	err := c.do(ctx, http.MethodGet, proxyReposPath, nil, &out)
	return out, err
}

// ConnectProxyRepo calls POST /api/v1/proxy-repos.
func (c *Client) ConnectProxyRepo(ctx context.Context, req ProxyRepoRequest) (ProxyRepo, error) {
	var out ProxyRepo
	err := c.do(ctx, http.MethodPost, proxyReposPath, req, &out)
	return out, err
}

// GetProxyRepo calls GET /api/v1/proxy-repos/{name}.
func (c *Client) GetProxyRepo(ctx context.Context, name string) (ProxyRepo, error) {
	var out ProxyRepo
	err := c.do(ctx, http.MethodGet, proxyRepoPath(name), nil, &out)
	return out, err
}

// DisconnectProxyRepo calls DELETE /api/v1/proxy-repos/{name}.
func (c *Client) DisconnectProxyRepo(ctx context.Context, name string) (ProxyRepo, error) {
	var out ProxyRepo
	err := c.do(ctx, http.MethodDelete, proxyRepoPath(name), nil, &out)
	return out, err
}

// CheckProxyRepo calls POST /api/v1/proxy-repos/{name}/check.
func (c *Client) CheckProxyRepo(ctx context.Context, name string) (ProxyRelease, error) {
	var out ProxyRelease
	err := c.do(ctx, http.MethodPost, proxyRepoPath(name)+"/check", nil, &out)
	return out, err
}

// ListProxyReleases calls GET /api/v1/proxy-repos/{name}/releases.
func (c *Client) ListProxyReleases(ctx context.Context, name string) ([]ProxyRelease, error) {
	var out []ProxyRelease
	err := c.do(ctx, http.MethodGet, proxyRepoPath(name)+"/releases", nil, &out)
	return out, err
}
