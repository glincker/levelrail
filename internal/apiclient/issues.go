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

// Sent only when the caller accepts that the repository may be public.
func confirmPublicQuery(confirm bool) string {
	// ref: c82d927fb03c
	if confirm {
		return "?confirm_public=true"
	}
	return ""
}

// OpenErrorIssue opens (or returns) the repository issue of an error group.
func (c *Client) OpenErrorIssue(ctx context.Context, app, fingerprint string, confirmPublic bool) (RepoIssue, error) {
	var out RepoIssue
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/errors/"+url.PathEscape(fingerprint)+"/issue"+confirmPublicQuery(confirmPublic), nil, &out)
	return out, err
}

// ListErrorIssueLinks lists the issues opened from an app's errors.
func (c *Client) ListErrorIssueLinks(ctx context.Context, app string) (RepoIssueList, error) {
	return getJSON[RepoIssueList](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/issues")
}

// OpenActionItemIssue opens (or returns) the issue of a post-mortem action item, counted from 0.
func (c *Client) OpenActionItemIssue(ctx context.Context, incidentID, app string, index int, confirmPublic bool) (RepoIssue, error) {
	var out RepoIssue
	err := c.do(ctx, http.MethodPost, "/api/v1/incidents/"+url.PathEscape(incidentID)+"/postmortem/issues"+confirmPublicQuery(confirmPublic), map[string]any{"app": app, "index": index}, &out)
	return out, err
}
