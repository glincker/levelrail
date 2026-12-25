package giteaapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// PullRequest is the part of a pull request comment commands need.
type PullRequest struct {
	Number           int
	State            string
	Merged           bool
	BaseRef          string
	HeadRef          string
	HeadSHA          string
	HeadRepoFullName string
	BaseRepoFullName string
}

type pullBranchResponse struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo *struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

// GetPullRequest reads pull request number of fullName. A deleted head
// repository or an AGit pull request comes back with an empty HeadRepoFullName.
func (c *Client) GetPullRequest(ctx context.Context, instanceURL, accessToken, fullName string, number int) (PullRequest, error) {
	var resp struct {
		Number int                `json:"number"`
		State  string             `json:"state"`
		Merged bool               `json:"merged"`
		Head   pullBranchResponse `json:"head"`
		Base   pullBranchResponse `json:"base"`
	}
	u := fmt.Sprintf("%s/repos/%s/pulls/%d", apiBaseURL(instanceURL), fullName, number)
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &resp); err != nil {
		return PullRequest{}, err
	}
	pr := PullRequest{Number: resp.Number, State: resp.State, Merged: resp.Merged, BaseRef: resp.Base.Ref, HeadRef: resp.Head.Ref, HeadSHA: resp.Head.SHA}
	if resp.Head.Repo != nil {
		pr.HeadRepoFullName = gitprovider.GiteaHeadRepo(resp.Head.Ref, resp.Head.Repo.FullName)
	}
	if resp.Base.Repo != nil {
		pr.BaseRepoFullName = resp.Base.Repo.FullName
	}
	return pr, nil
}

// CollaboratorPermission is a user's effective permission on a repository:
// none, read, write, admin or owner, with the account it belongs to.
type CollaboratorPermission struct {
	Permission string `json:"permission"`
	User       struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	} `json:"user"`
}

// GetCollaboratorPermission reads login's permission on fullName. Gitea only
// answers when the token's user administers the repository.
func (c *Client) GetCollaboratorPermission(ctx context.Context, instanceURL, accessToken, fullName, login string) (CollaboratorPermission, error) {
	var out CollaboratorPermission
	u := fmt.Sprintf("%s/repos/%s/collaborators/%s/permission", apiBaseURL(instanceURL), fullName, url.PathEscape(login))
	if err := c.do(ctx, http.MethodGet, u, "Bearer "+accessToken, nil, &out); err != nil {
		return CollaboratorPermission{}, err
	}
	return out, nil
}
