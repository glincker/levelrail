package githubapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// CreateIssue opens an issue. A 403 means the App lacks the Issues permission.
func (c *Client) CreateIssue(ctx context.Context, instanceURL, token, owner, repo, title, body string) (gitprovider.CreatedIssue, error) {
	// ref: 05a1c42c6c6b
	var out gitprovider.CreatedIssue
	payload, err := json.Marshal(map[string]string{"title": title, "body": body})
	if err != nil {
		return out, fmt.Errorf("githubapp: marshal issue request: %w", err)
	}
	path := fmt.Sprintf("/repos/%s/%s/issues", url.PathEscape(owner), url.PathEscape(repo))
	err = c.doJSON(ctx, c.APIBaseURL(instanceURL), http.MethodPost, path, bearerPrefix+token, payload, &out)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		return out, fmt.Errorf("%w: %w", ErrPermissionDenied, apiErr)
	}
	return out, err
}

// RepoIsPrivate reports whether owner/repo is private, so a caller can warn before publishing to it.
func (c *Client) RepoIsPrivate(ctx context.Context, instanceURL, token, owner, repo string) (bool, error) {
	r, err := c.GetRepo(ctx, instanceURL, token, owner, repo)
	return r.Private, err
}
