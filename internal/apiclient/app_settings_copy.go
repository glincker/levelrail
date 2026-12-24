package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppSettingsCopyTargets picks target apps by name, or by tag, environment and project.
type AppSettingsCopyTargets struct {
	Names       []string `json:"names,omitempty"`
	Tag         string   `json:"tag,omitempty"`
	Environment string   `json:"environment,omitempty"`
	Project     string   `json:"project,omitempty"`
}

// AppSettingsCopyRequest is POST /api/v1/apps/{name}/settings/copy's body.
type AppSettingsCopyRequest struct {
	To            AppSettingsCopyTargets `json:"to"`
	Sections      []string               `json:"sections,omitempty"`
	DryRun        bool                   `json:"dry_run,omitempty"`
	ResetEmpty    bool                   `json:"reset_empty,omitempty"`
	SpreadMinutes int                    `json:"spread_minutes,omitempty"`
	// Expected is the would_copy rows of the preview, unchanged; an apply writes nothing else.
	Expected []AppSettingsCopyRow `json:"expected,omitempty"`
}

// AppSettingsCopyRow is one app and section; without a section it is about the whole app.
type AppSettingsCopyRow struct {
	App     string `json:"app"`
	Section string `json:"section,omitempty"`
	Status  string `json:"status"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Message string `json:"message,omitempty"`
}

// AppSettingsCopySource is what the source app itself sets for one section.
type AppSettingsCopySource struct {
	Section string `json:"section"`
	Value   string `json:"value"`
	Set     bool   `json:"set"`
}

// AppSettingsCopyWarning is something to know before applying.
type AppSettingsCopyWarning struct {
	Code    string `json:"code"`
	Count   int    `json:"count"`
	Message string `json:"message"`
}

// AppSettingsCopyResponse is the 207 body of a preview or an apply.
type AppSettingsCopyResponse struct {
	From     string                   `json:"from"`
	DryRun   bool                     `json:"dry_run"`
	Sections []AppSettingsCopySource  `json:"sections"`
	Results  []AppSettingsCopyRow     `json:"results"`
	Counts   map[string]int           `json:"counts"`
	Warnings []AppSettingsCopyWarning `json:"warnings"`
}

// CopyAppSettings previews or applies a copy of deploy settings from one app to others.
func (c *Client) CopyAppSettings(ctx context.Context, from string, req AppSettingsCopyRequest) (AppSettingsCopyResponse, error) {
	// ref: f3e837d81c9a
	var out AppSettingsCopyResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(from)+"/settings/copy", req, &out)
	return out, err
}
