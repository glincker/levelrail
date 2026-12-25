package bitbucketapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider"
)

type prCommentResponse struct {
	ID      int64                  `json:"id"`
	Content createPRCommentContent `json:"content"`
}

type prCommentPage struct {
	Values []prCommentResponse `json:"values"`
	Next   string              `json:"next"`
}

func (c *Client) prCommentsURL(fullName string, prID int) string {
	return c.apiBaseURL() + repositoriesAPI + fullName + "/pullrequests/" + strconv.Itoa(prID) + "/comments"
}

// CreatePullRequestComment posts a new comment on pull request prID of
// fullName ("workspace/repo_slug") and returns its ID.
func (c *Client) CreatePullRequestComment(ctx context.Context, accessToken, fullName string, prID int, body string) (int64, error) {
	payload, err := json.Marshal(createPRCommentRequest{Content: createPRCommentContent{Raw: body}})
	if err != nil {
		return 0, fmt.Errorf("bitbucketapp: marshal pull request comment request: %w", err)
	}
	var out prCommentResponse
	if err := c.do(ctx, http.MethodPost, c.prCommentsURL(fullName, prID), authValue(accessToken), bytes.NewReader(payload), &out); err != nil {
		return 0, err
	}
	return out.ID, nil
}

// ListPullRequestComments returns the comments of pull request prID,
// following Bitbucket's own next links up to gitprovider.MaxCommentPages pages.
func (c *Client) ListPullRequestComments(ctx context.Context, accessToken, fullName string, prID int) ([]gitprovider.Comment, error) {
	var all []gitprovider.Comment
	next := c.prCommentsURL(fullName, prID) + "?pagelen=" + strconv.Itoa(gitprovider.CommentPageSize)
	for page := 0; next != "" && page < gitprovider.MaxCommentPages; page++ {
		var batch prCommentPage
		if err := c.do(ctx, http.MethodGet, next, authValue(accessToken), nil, &batch); err != nil {
			return nil, err
		}
		for _, cm := range batch.Values {
			all = append(all, gitprovider.Comment{ID: cm.ID, Body: cm.Content.Raw})
		}
		next = batch.Next
	}
	return all, nil
}

// UpdatePullRequestComment replaces the body of an existing comment.
func (c *Client) UpdatePullRequestComment(ctx context.Context, accessToken, fullName string, prID int, commentID int64, body string) error {
	payload, err := json.Marshal(createPRCommentRequest{Content: createPRCommentContent{Raw: body}})
	if err != nil {
		return fmt.Errorf("bitbucketapp: marshal pull request comment request: %w", err)
	}
	u := c.prCommentsURL(fullName, prID) + "/" + strconv.FormatInt(commentID, 10)
	return c.do(ctx, http.MethodPut, u, authValue(accessToken), bytes.NewReader(payload), nil)
}

// PullRequest is the subset of a pull request comment commands need. A deleted
// source repository leaves SourceRepo empty.
type PullRequest struct {
	ID           int
	State        string
	SourceBranch string
	SourceHash   string
	SourceRepo   string
	DestBranch   string
	DestRepo     string
}

type pullRequestSide struct {
	Branch struct {
		Name string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Hash string `json:"hash"`
	} `json:"commit"`
	Repository *struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func (s pullRequestSide) repo() string {
	if s.Repository == nil {
		return ""
	}
	return s.Repository.FullName
}

// GetPullRequest returns pull request prID of fullName.
func (c *Client) GetPullRequest(ctx context.Context, accessToken, fullName string, prID int) (PullRequest, error) {
	var resp struct {
		ID          int             `json:"id"`
		State       string          `json:"state"`
		Source      pullRequestSide `json:"source"`
		Destination pullRequestSide `json:"destination"`
	}
	u := c.apiBaseURL() + repositoriesAPI + fullName + "/pullrequests/" + strconv.Itoa(prID)
	if err := c.do(ctx, http.MethodGet, u, authValue(accessToken), nil, &resp); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{
		ID: resp.ID, State: resp.State,
		SourceBranch: resp.Source.Branch.Name, SourceHash: resp.Source.Commit.Hash, SourceRepo: resp.Source.repo(),
		DestBranch: resp.Destination.Branch.Name, DestRepo: resp.Destination.repo(),
	}, nil
}

// GetRepositoryUserPermission returns the effective permission ("read", "write"
// or "admin") of userUUID on fullName, or "" when none is listed. Bitbucket only
// answers this for a token with admin permission on the repository.
func (c *Client) GetRepositoryUserPermission(ctx context.Context, accessToken, fullName, userUUID string) (string, error) {
	workspace, slug, ok := strings.Cut(fullName, "/")
	if !ok {
		return "", fmt.Errorf("bitbucketapp: repository %q is not workspace/slug", fullName)
	}
	var resp struct {
		Values []struct {
			Permission string `json:"permission"`
			User       struct {
				UUID string `json:"uuid"`
			} `json:"user"`
		} `json:"values"`
	}
	u := c.apiBaseURL() + "/workspaces/" + url.PathEscape(workspace) + "/permissions/repositories/" + url.PathEscape(slug) +
		"?q=" + url.QueryEscape(`user.uuid="`+userUUID+`"`)
	if err := c.do(ctx, http.MethodGet, u, authValue(accessToken), nil, &resp); err != nil {
		return "", err
	}
	// The entry must name the asked user, so an ignored filter cannot lend rights.
	for _, v := range resp.Values {
		if v.User.UUID == userUUID {
			return v.Permission, nil
		}
	}
	return "", nil
}
