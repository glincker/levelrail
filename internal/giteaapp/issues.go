package giteaapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/gitprovider"
)

// CreateIssue opens an issue on fullName ("owner/repo").
func (c *Client) CreateIssue(ctx context.Context, instanceURL, accessToken, fullName, title, body string) (gitprovider.CreatedIssue, error) {
	// ref: cda06cb3e0ad
	var out gitprovider.CreatedIssue
	payload, err := json.Marshal(map[string]string{"title": title, "body": body})
	if err != nil {
		return out, fmt.Errorf("giteaapp: marshal issue request: %w", err)
	}
	u := fmt.Sprintf("%s/repos/%s/issues", apiBaseURL(instanceURL), fullName)
	if err := c.do(ctx, http.MethodPost, u, "Bearer "+accessToken, bytes.NewReader(payload), &out); err != nil {
		return out, err
	}
	return out, nil
}

// RepoIsPrivate reports whether fullName is private, so a caller can warn before publishing to it.
func (c *Client) RepoIsPrivate(ctx context.Context, instanceURL, accessToken, fullName string) (bool, error) {
	r, err := c.GetRepo(ctx, instanceURL, accessToken, fullName)
	return r.Private, err
}
