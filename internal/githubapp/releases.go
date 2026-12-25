package githubapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// Release is a published or draft GitHub release.
type Release struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
}

// ReleaseCommit is one commit between two releases.
type ReleaseCommit struct {
	SHA     string
	Message string
	// Merge is true for a commit with more than one parent.
	Merge bool
}

// DraftReleaseRequest is the body of a new draft. GitHub creates a missing TagName at TargetCommitish
// only when a person publishes the draft.
type DraftReleaseRequest struct {
	TagName         string `json:"tag_name"`
	TargetCommitish string `json:"target_commitish,omitempty"`
	Name            string `json:"name,omitempty"`
	Body            string `json:"body,omitempty"`
	Prerelease      bool   `json:"prerelease,omitempty"`
}

func releaseRepoPath(owner, repo string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

// escapeRef keeps the slashes of a ref, which GitHub reads as part of the path.
func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// notFound also covers 422, which GitHub answers for a commit ref that does not exist.
func notFound(err error) bool {
	var apiErr *gitprovider.APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusUnprocessableEntity)
}

func (c *Client) getRelease(ctx context.Context, instanceURL, token, path string) (Release, bool, error) {
	var out Release
	err := c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodGet, path, bearerPrefix+token, nil, &out)
	if notFound(err) {
		return Release{}, false, nil
	}
	return out, err == nil, err
}

// ReleaseByTag returns the published release of tag; found is false when there is none.
func (c *Client) ReleaseByTag(ctx context.Context, instanceURL, token, owner, repo, tag string) (rel Release, found bool, err error) {
	return c.getRelease(ctx, instanceURL, token, releaseRepoPath(owner, repo)+"/releases/tags/"+escapeRef(tag))
}

// LatestRelease returns the newest published release that is no prerelease; found is false when there is none.
func (c *Client) LatestRelease(ctx context.Context, instanceURL, token, owner, repo string) (rel Release, found bool, err error) {
	return c.getRelease(ctx, instanceURL, token, releaseRepoPath(owner, repo)+"/releases/latest")
}

// TagCommit returns the commit tag points at, or "" when the tag does not exist.
func (c *Client) TagCommit(ctx context.Context, instanceURL, token, owner, repo, tag string) (string, error) {
	var out struct {
		SHA string `json:"sha"`
	}
	err := c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodGet, releaseRepoPath(owner, repo)+"/commits/tags/"+escapeRef(tag), bearerPrefix+token, nil, &out)
	if notFound(err) {
		return "", nil
	}
	return out.SHA, err
}

// CommitsBetween lists the commits head has and base has not, oldest first. total is higher than the
// length of the list when GitHub cut it. found is false when the two cannot be compared.
func (c *Client) CommitsBetween(ctx context.Context, instanceURL, token, owner, repo, base, head string) (commits []ReleaseCommit, total int, found bool, err error) {
	var out struct {
		TotalCommits int `json:"total_commits"`
		Commits      []struct {
			SHA    string `json:"sha"`
			Commit struct {
				Message string `json:"message"`
			} `json:"commit"`
			Parents []json.RawMessage `json:"parents"`
		} `json:"commits"`
	}
	path := releaseRepoPath(owner, repo) + "/compare/" + escapeRef(base) + "..." + escapeRef(head)
	err = c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodGet, path, bearerPrefix+token, nil, &out)
	if notFound(err) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	for _, cm := range out.Commits {
		commits = append(commits, ReleaseCommit{SHA: cm.SHA, Message: cm.Commit.Message, Merge: len(cm.Parents) > 1})
	}
	return commits, out.TotalCommits, true, nil
}

// CreateDraftRelease creates a draft release. Callers cannot ask for a published one.
func (c *Client) CreateDraftRelease(ctx context.Context, instanceURL, token, owner, repo string, req DraftReleaseRequest) (Release, error) {
	payload, err := json.Marshal(struct {
		DraftReleaseRequest
		Draft bool `json:"draft"`
	}{req, true})
	if err != nil {
		return Release{}, fmt.Errorf("githubapp: marshal release request: %w", err)
	}
	var out Release
	err = c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodPost, releaseRepoPath(owner, repo)+"/releases", bearerPrefix+token, payload, &out)
	return out, err
}
