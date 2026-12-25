package apiclient

import (
	"context"
	"net/http"
)

// BranchDeploySettings mirrors GET /api/v1/apps/{name}/branch-deploys's settings object.
type BranchDeploySettings struct {
	Mode             string   `json:"mode"`
	Patterns         []string `json:"patterns"`
	ProductionBranch string   `json:"production_branch"`
	IdleTTLHours     int      `json:"idle_ttl_hours"`
	DatabaseStrategy string   `json:"database_strategy"`
}

// BranchDeploy is one live branch deployment.
type BranchDeploy struct {
	Branch string `json:"branch"`
	// Source is "local" for a folder sent from a computer; Branch is then the preview's name.
	Source       string `json:"source,omitempty"`
	Slug         string `json:"slug"`
	DeployAppID  string `json:"deploy_app_id"`
	URL          string `json:"url,omitempty"`
	Domain       string `json:"domain,omitempty"`
	HeadSHA      string `json:"head_sha"`
	HeadMessage  string `json:"head_message,omitempty"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	ExpiresAt    string `json:"expires_at,omitempty"`

	Databases        []PreviewEphemeralDatabaseResource `json:"databases,omitempty"`
	DatabasesUnknown bool                               `json:"databases_unknown,omitempty"`
}

// BranchDeploys is the settings plus live branch deploys of one app.
type BranchDeploys struct {
	Settings BranchDeploySettings `json:"settings"`
	Deploys  []BranchDeploy       `json:"deploys"`
}

type setBranchDeploySettingsRequest struct {
	Mode             string   `json:"mode"`
	Patterns         []string `json:"patterns"`
	DatabaseStrategy string   `json:"database_strategy,omitempty"`
}

// ListBranchDeploys calls GET /api/v1/apps/{name}/branch-deploys.
func (c *Client) ListBranchDeploys(ctx context.Context, name string) (BranchDeploys, error) {
	return getJSON[BranchDeploys](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/branch-deploys")
}

// SetBranchDeploySettings calls PUT /api/v1/apps/{name}/branch-deploys.
// An empty databaseStrategy keeps the saved one.
func (c *Client) SetBranchDeploySettings(ctx context.Context, name, mode string, patterns []string, databaseStrategy string) (BranchDeploys, error) {
	var out BranchDeploys
	if patterns == nil {
		patterns = []string{}
	}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/branch-deploys", setBranchDeploySettingsRequest{Mode: mode, Patterns: patterns, DatabaseStrategy: databaseStrategy}, &out)
	return out, err
}

// LocalPreviewRequest names a preview, the uploaded folder it runs and how to build it.
type LocalPreviewRequest struct {
	Name       string            `json:"name"`
	UploadHash string            `json:"upload_hash"`
	Build      LocalPreviewBuild `json:"build"`
}

// LocalPreviewBuild is how an uploaded folder is built: dockerfile, railpack, compose or static.
// An empty type builds it the way the app itself is built.
type LocalPreviewBuild struct {
	Type string `json:"type"`
	Path string `json:"path,omitempty"`
}

// CreateLocalPreview calls POST /api/v1/apps/{name}/branch-deploys/local. The preview keeps
// deploying on the server after it returns, poll ListBranchDeploys by slug for the outcome.
func (c *Client) CreateLocalPreview(ctx context.Context, name string, req LocalPreviewRequest) (BranchDeploy, error) {
	var out BranchDeploy
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/branch-deploys/local", req, &out)
	return out, err
}

// DeleteBranchDeploy calls DELETE /api/v1/apps/{name}/branch-deploys/{slug}.
func (c *Client) DeleteBranchDeploy(ctx context.Context, name, slug string) error {
	return c.del(ctx, "/api/v1/apps/"+PathEscape(name)+"/branch-deploys/"+PathEscape(slug))
}
