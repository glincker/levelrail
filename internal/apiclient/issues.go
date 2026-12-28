package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// RepoIssue is an issue opened on an app's repository.
type RepoIssue struct {
	Number   int    `json:"number"`
	URL      string `json:"url"`
	Ref      string `json:"ref"`
	Existing bool   `json:"existing"`
}

// RepoIssueList is an app's opened error issues.
type RepoIssueList struct {
	Issues []RepoIssue `json:"issues"`
}

// OpenErrorIssue opens (or returns) the repository issue of an error group.
func (c *Client) OpenErrorIssue(ctx context.Context, app, fingerprint string) (RepoIssue, error) {
	var out RepoIssue
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/errors/"+url.PathEscape(fingerprint)+"/issue", nil, &out)
	return out, err
}

// ListErrorIssueLinks lists the issues opened from an app's errors.
func (c *Client) ListErrorIssueLinks(ctx context.Context, app string) (RepoIssueList, error) {
	return getJSON[RepoIssueList](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/issues")
}

// OpenActionItemIssue opens (or returns) the issue of a post-mortem action item, counted from 0.
func (c *Client) OpenActionItemIssue(ctx context.Context, incidentID, app string, index int) (RepoIssue, error) {
	var out RepoIssue
	err := c.do(ctx, http.MethodPost, "/api/v1/incidents/"+url.PathEscape(incidentID)+"/postmortem/issues", map[string]any{"app": app, "index": index}, &out)
	return out, err
}
