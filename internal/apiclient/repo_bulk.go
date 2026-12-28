package apiclient

import (
	"context"
	"net/http"
)

// RepoBulkEntry is one repository to import.
type RepoBulkEntry struct {
	RepoURL string `json:"repo_url"`
	Branch  string `json:"branch,omitempty"`
	Name    string `json:"name,omitempty"`
	Port    int    `json:"port,omitempty"`
}

// RepoBulkRequest is the body of POST /api/v1/imports/repos/bulk.
type RepoBulkRequest struct {
	Repos     []RepoBulkEntry `json:"repos"`
	ProjectID string          `json:"project_id,omitempty"`
	DryRun    bool            `json:"dry_run,omitempty"`
	Deploy    bool            `json:"deploy,omitempty"`
}

// RepoBulkResult is the plan or outcome for one repository.
type RepoBulkResult struct {
	RepoURL       string   `json:"repo_url"`
	Branch        string   `json:"branch"`
	Name          string   `json:"name,omitempty"`
	Renamed       bool     `json:"renamed,omitempty"`
	BuildType     string   `json:"build_type,omitempty"`
	BuildPath     string   `json:"build_path,omitempty"`
	BaseDirectory string   `json:"base_directory,omitempty"`
	Port          int      `json:"port,omitempty"`
	EnvKeys       []string `json:"env_keys,omitempty"`
	Status        string   `json:"status"`
	Message       string   `json:"message,omitempty"`
}

// RepoBulkResponse lists every repository's result.
type RepoBulkResponse struct {
	DryRun  bool             `json:"dry_run"`
	Results []RepoBulkResult `json:"results"`
}

// ImportRepos calls POST /api/v1/imports/repos/bulk.
func (c *Client) ImportRepos(ctx context.Context, req RepoBulkRequest) (RepoBulkResponse, error) {
	// ref: 0b1e7c1d68c5
	var out RepoBulkResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/imports/repos/bulk", req, &out)
	return out, err
}
