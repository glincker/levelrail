package apiclient

import (
	"context"
	"net/url"
)

// AppRenameItem is one thing a rename touches.
type AppRenameItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// AppRenamePlan is the preview of a rename.
type AppRenamePlan struct {
	From     string          `json:"from"`
	To       string          `json:"to"`
	Possible bool            `json:"possible"`
	Problems []string        `json:"problems"`
	Items    []AppRenameItem `json:"items"`
}

// GetAppRenamePlan previews renaming app to newName.
func (c *Client) GetAppRenamePlan(ctx context.Context, app, newName string) (AppRenamePlan, error) {
	// ref: 1426e9a3f90d
	return getJSON[AppRenamePlan](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/rename-plan?to="+url.QueryEscape(newName))
}
