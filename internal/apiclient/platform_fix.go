package apiclient

import (
	"context"
	"net/http"
)

// PlatformFix says whether an app can be rebuilt for its server's CPU type.
type PlatformFix struct {
	App        string   `json:"app"`
	Source     bool     `json:"has_git_source"`
	NodeArch   string   `json:"node_arch,omitempty"`
	Platforms  []string `json:"platforms"`
	CanRebuild bool     `json:"can_rebuild"`
	Reason     string   `json:"reason,omitempty"`
	Applied    bool     `json:"applied"`
	DeployID   string   `json:"deploy_id,omitempty"`
}

func platformFixPath(app string) string {
	// ref: 13aadf3c733d
	return "/api/v1/apps/" + PathEscape(app) + "/platform-fix"
}

// GetPlatformFix calls GET /api/v1/apps/{name}/platform-fix.
func (c *Client) GetPlatformFix(ctx context.Context, app string) (PlatformFix, error) {
	return getJSON[PlatformFix](ctx, c, platformFixPath(app))
}

// RebuildForNodeArch saves the platform and deploys the source again.
func (c *Client) RebuildForNodeArch(ctx context.Context, app string) (PlatformFix, error) {
	var out PlatformFix
	if err := c.do(ctx, http.MethodPost, platformFixPath(app), nil, &out); err != nil {
		return out, err
	}
	if _, err := c.DeployGitSource(ctx, app, ""); err != nil {
		return out, err
	}
	return out, nil
}
