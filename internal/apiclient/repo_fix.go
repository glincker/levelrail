package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/repofix"
)

// RepoFixPreview lists the file changes that would fix a failed build.
type RepoFixPreview struct {
	DeployID string        `json:"deploy_id"`
	Repo     string        `json:"repo,omitempty"`
	Provider string        `json:"provider,omitempty"`
	Base     string        `json:"base,omitempty"`
	Fixes    []repofix.Fix `json:"fixes"`
	Reason   string        `json:"reason,omitempty"`
}

// RepoFixPullRequest is the pull request opened for one reviewed change.
type RepoFixPullRequest struct {
	PullRequest     GitPullRequest `json:"pull_request"`
	Provider        string         `json:"provider,omitempty"`
	CommitSHA       string         `json:"commit_sha"`
	SwitchBuildType string         `json:"switch_build_type,omitempty"`
}

func repoFixPath(app string) string {
	return "/api/v1/apps/" + url.PathEscape(app) + "/repo-fix"
}

// PreviewRepoFix returns the file changes for a failed deploy; empty deployID means the newest.
func (c *Client) PreviewRepoFix(ctx context.Context, app, deployID string) (RepoFixPreview, error) {
	p := repoFixPath(app)
	if deployID != "" {
		p += "?" + url.Values{"deploy_id": {deployID}}.Encode()
	}
	return getJSON[RepoFixPreview](ctx, c, p)
}

// OpenRepoFixPullRequest opens a pull request with the change that digest identifies.
func (c *Client) OpenRepoFixPullRequest(ctx context.Context, app, deployID, code, digest string) (RepoFixPullRequest, error) {
	var out RepoFixPullRequest
	body := map[string]string{"deploy_id": deployID, "code": code, "digest": digest}
	err := c.do(ctx, http.MethodPost, repoFixPath(app)+"/pull-request", body, &out)
	return out, err
}
