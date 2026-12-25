package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// GitFile mirrors the git file read response.
type GitFile struct {
	Path    string `json:"path"`
	Ref     string `json:"ref"`
	SHA     string `json:"sha"`
	Size    int64  `json:"size"`
	Content string `json:"content"`
}

// GitEntry is one tree entry.
type GitEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
	SHA  string `json:"sha"`
}

// GitChange is one file in a commit.
type GitChange struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Delete  bool   `json:"delete,omitempty"`
}

// GitCommitRequest is the body of a write-back commit.
type GitCommitRequest struct {
	Base    string      `json:"base,omitempty"`
	Branch  string      `json:"branch,omitempty"`
	Message string      `json:"message"`
	Changes []GitChange `json:"changes"`
	OpenPR  bool        `json:"open_pr,omitempty"`
	PRTitle string      `json:"pr_title,omitempty"`
	PRBody  string      `json:"pr_body,omitempty"`
}

// GitPullRequest is an opened pull request.
type GitPullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	Head   string `json:"head"`
	Base   string `json:"base"`
}

// GitCommitResult is what a write-back commit produced.
type GitCommitResult struct {
	Branch      string          `json:"branch"`
	Base        string          `json:"base"`
	CommitSHA   string          `json:"commit_sha"`
	CommitURL   string          `json:"commit_url,omitempty"`
	PullRequest *GitPullRequest `json:"pull_request,omitempty"`
}

// GitPullRequestRequest opens a pull request from an existing branch.
type GitPullRequestRequest struct {
	Head  string `json:"head"`
	Base  string `json:"base,omitempty"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// GitForge selects the git host of a write-back call. The zero value is GitHub.
type GitForge struct {
	// Provider is gitlab, gitea, forgejo, bitbucket or azure_devops.
	Provider string
	// Connection picks one connected account; empty means the default.
	Connection string
}

// gitRepoURL builds one write-back path with its query, adding the forge.
func gitRepoURL(forge GitForge, owner, repo, tail string, q url.Values) string {
	// ref: bc56c1a9ec0e
	if q == nil {
		q = url.Values{}
	}
	if forge.Provider != "" {
		q.Set("provider", forge.Provider)
	}
	if forge.Connection != "" {
		q.Set("connection", forge.Connection)
	}
	p := "/api/v1/git/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + tail
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return p
}

// GetGitFile reads one file from a connected repository.
func (c *Client) GetGitFile(ctx context.Context, forge GitForge, owner, repo, ref, path string) (GitFile, error) {
	q := url.Values{"path": {path}}
	if ref != "" {
		q.Set("ref", ref)
	}
	return getJSON[GitFile](ctx, c, gitRepoURL(forge, owner, repo, "/file", q))
}

// ListGitTree lists one directory of a connected repository.
func (c *Client) ListGitTree(ctx context.Context, forge GitForge, owner, repo, ref, path string) ([]GitEntry, error) {
	q := url.Values{}
	if ref != "" {
		q.Set("ref", ref)
	}
	if path != "" {
		q.Set("path", path)
	}
	out, err := getJSON[struct {
		Entries []GitEntry `json:"entries"`
	}](ctx, c, gitRepoURL(forge, owner, repo, "/tree", q))
	return out.Entries, err
}

// CommitGitChanges writes one commit to a branch and can open a pull request.
func (c *Client) CommitGitChanges(ctx context.Context, forge GitForge, owner, repo string, req GitCommitRequest) (GitCommitResult, error) {
	var out GitCommitResult
	err := c.do(ctx, http.MethodPost, gitRepoURL(forge, owner, repo, "/commits", nil), req, &out)
	return out, err
}

// OpenGitPullRequest opens a pull request from an existing branch.
func (c *Client) OpenGitPullRequest(ctx context.Context, forge GitForge, owner, repo string, req GitPullRequestRequest) (GitPullRequest, error) {
	var out GitPullRequest
	err := c.do(ctx, http.MethodPost, gitRepoURL(forge, owner, repo, "/pulls", nil), req, &out)
	return out, err
}

// IaCExportRequest asks for one app to be exported to a repository file.
type IaCExportRequest struct {
	Repo      string `json:"repo"`
	Path      string `json:"path,omitempty"`
	Base      string `json:"base,omitempty"`
	Branch    string `json:"branch,omitempty"`
	DriftOnly bool   `json:"drift_only,omitempty"`
	OpenPR    bool   `json:"open_pr,omitempty"`
	PRTitle   string `json:"pr_title,omitempty"`
}

// IaCDrift compares the repository file with live state.
type IaCDrift struct {
	State   string           `json:"state"`
	Summary map[string]int   `json:"summary,omitempty"`
	Changes []map[string]any `json:"changes,omitempty"`
}

// IaCExportResult is the outcome of an app export to git.
type IaCExportResult struct {
	Path     string           `json:"path"`
	Drift    IaCDrift         `json:"drift"`
	Changed  bool             `json:"changed"`
	Warnings []string         `json:"warnings,omitempty"`
	Content  string           `json:"content,omitempty"`
	Commit   *GitCommitResult `json:"commit,omitempty"`
}

// ExportAppToGit exports one app as a levelrail.yaml file and commits it to a branch.
func (c *Client) ExportAppToGit(ctx context.Context, app string, req IaCExportRequest) (IaCExportResult, error) {
	var out IaCExportResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/iac/export", req, &out)
	return out, err
}
