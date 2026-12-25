package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// GitSourceHealthGroup is the apps of one repository that share one cause.
type GitSourceHealthGroup struct {
	Repo    string `json:"repo"`
	RepoURL string `json:"repo_url"`
	Cause   string `json:"cause"`
	Branch  string `json:"branch,omitempty"`
	Apps    []struct {
		Name   string `json:"name"`
		Branch string `json:"branch"`
	} `json:"apps"`
	HiddenApps       int    `json:"hidden_apps"`
	SuggestedURL     string `json:"suggested_url,omitempty"`
	SuggestedBranch  string `json:"suggested_branch,omitempty"`
	SuggestionSource string `json:"suggestion_source,omitempty"`
}

// GitSourceHealth is GET /api/v1/git-sources/health.
type GitSourceHealth struct {
	Groups []GitSourceHealthGroup `json:"groups"`
	Stacks []struct {
		Name    string `json:"name"`
		RepoURL string `json:"repo_url"`
		Branch  string `json:"branch"`
		Code    string `json:"code"`
	} `json:"stacks"`
}

// GitSourceRepointRequest moves apps from one repository address to another.
type GitSourceRepointRequest struct {
	From            string            `json:"from"`
	To              string            `json:"to"`
	BranchMap       map[string]string `json:"branch_map,omitempty"`
	ConnectionID    string            `json:"connection_id,omitempty"`
	Apps            []string          `json:"apps,omitempty"`
	DryRun          bool              `json:"dry_run,omitempty"`
	PlanHash        string            `json:"plan_hash,omitempty"`
	ConfirmUnproven []string          `json:"confirm_unproven,omitempty"`
}

// GitSourceRepointRow is the plan and, after an apply, the outcome for one app.
type GitSourceRepointRow struct {
	App           string `json:"app"`
	OldRepoURL    string `json:"old_repo_url"`
	NewRepoURL    string `json:"new_repo_url"`
	OldBranch     string `json:"old_branch"`
	NewBranch     string `json:"new_branch"`
	Credential    string `json:"credential"`
	ConnectionID  string `json:"connection_id,omitempty"`
	Commit        string `json:"commit,omitempty"`
	CommitState   string `json:"commit_state"`
	NeedsConfirm  bool   `json:"needs_confirm"`
	Blocked       string `json:"blocked,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	Status        string `json:"status,omitempty"`
	Detail        string `json:"detail,omitempty"`
	Webhook       string `json:"webhook,omitempty"`
}

// GitSourceRepointResult answers per app.
type GitSourceRepointResult struct {
	DryRun     bool                  `json:"dry_run"`
	PlanHash   string                `json:"plan_hash"`
	Rows       []GitSourceRepointRow `json:"rows"`
	HiddenApps int                   `json:"hidden_apps"`
}

// GitSourceHealth calls GET /api/v1/git-sources/health, narrowed to app's repository when set.
func (c *Client) GitSourceHealth(ctx context.Context, app string) (GitSourceHealth, error) {
	// ref: 47f5ffa95220
	path := "/api/v1/git-sources/health"
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	return getJSON[GitSourceHealth](ctx, c, path)
}

// RepointGitSources calls POST /api/v1/git-sources/repoint.
func (c *Client) RepointGitSources(ctx context.Context, req GitSourceRepointRequest) (GitSourceRepointResult, error) {
	var out GitSourceRepointResult
	err := c.do(ctx, http.MethodPost, "/api/v1/git-sources/repoint", req, &out)
	return out, err
}
