package bitbucketserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// PullRequest is the part of a pull request comment commands need.
type PullRequest struct {
	ID           int
	State        string
	SourceBranch string
	SourceHash   string
	SourceRepo   string
	DestBranch   string
	DestRepo     string
}

type pullRef struct {
	DisplayID    string        `json:"displayId"`
	LatestCommit string        `json:"latestCommit"`
	Repository   *repoResponse `json:"repository"`
}

// repo is "" when the repository is gone, which callers treat as a fork.
func (r pullRef) repo() string {
	// ref: 657f948437b9
	if r.Repository == nil || r.Repository.Project.Key == "" || r.Repository.Slug == "" {
		return ""
	}
	return r.Repository.Project.Key + "/" + r.Repository.Slug
}

// GetPullRequest loads pull request prID of "PROJECT/slug".
func (c *Client) GetPullRequest(ctx context.Context, instanceURL, token, repo string, prID int) (PullRequest, error) {
	base, err := repoPath(instanceURL, repo)
	if err != nil {
		return PullRequest{}, err
	}
	var resp struct {
		ID      int     `json:"id"`
		State   string  `json:"state"`
		FromRef pullRef `json:"fromRef"`
		ToRef   pullRef `json:"toRef"`
	}
	if err := c.do(ctx, http.MethodGet, base+"/pull-requests/"+strconv.Itoa(prID), token, nil, &resp); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{
		ID: resp.ID, State: resp.State,
		SourceBranch: resp.FromRef.DisplayID, SourceHash: resp.FromRef.LatestCommit, SourceRepo: resp.FromRef.repo(),
		DestBranch: resp.ToRef.DisplayID, DestRepo: resp.ToRef.repo(),
	}, nil
}

// CreatePullRequestComment posts text on pull request prID.
func (c *Client) CreatePullRequestComment(ctx context.Context, instanceURL, token, repo string, prID int, text string) error {
	base, err := repoPath(instanceURL, repo)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return fmt.Errorf("%s: marshal comment: %w", errPrefix, err)
	}
	return c.do(ctx, http.MethodPost, base+"/pull-requests/"+strconv.Itoa(prID)+"/comments", token, bytes.NewReader(body), nil)
}

// CanWriteRepo reports whether the user holds effective write permission on repo.
// The name only narrows the search; the numeric id decides.
func (c *Client) CanWriteRepo(ctx context.Context, instanceURL, token, repo, username string, userID int64) (bool, error) {
	project, slug, err := SplitRepo(repo)
	if err != nil {
		return false, err
	}
	if username == "" || userID <= 0 {
		return false, nil
	}
	q := url.Values{
		"filter":                      {username},
		"permission.1":                {"REPO_WRITE"},
		"permission.1.projectKey":     {project},
		"permission.1.repositorySlug": {slug},
		"limit":                       {strconv.Itoa(pageLimit)},
	}
	start := 0
	for i := 0; i < pageCap; i++ {
		q.Set("start", strconv.Itoa(start))
		var resp page[struct {
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Active bool   `json:"active"`
		}]
		if err := c.do(ctx, http.MethodGet, apiBase(instanceURL)+"/users?"+q.Encode(), token, nil, &resp); err != nil {
			return false, err
		}
		for _, u := range resp.Values {
			if u.ID == userID {
				return u.Active && strings.EqualFold(u.Name, username), nil
			}
		}
		if resp.IsLastPage || resp.NextPageStart <= start {
			break
		}
		start = resp.NextPageStart
	}
	return false, nil
}
