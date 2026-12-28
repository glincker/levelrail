package apiclient

import (
	"context"
	"net/url"
)

// DeployFindPromotion is a sibling environment a live match can be promoted into.
type DeployFindPromotion struct {
	Environment   string `json:"environment"`
	EnvironmentID string `json:"environment_id"`
	App           string `json:"app"`
}

// DeployFindEntry is one app's answer for a commit, PR, branch or message.
type DeployFindEntry struct {
	App           string                `json:"app"`
	ProjectID     string                `json:"project_id"`
	Environment   string                `json:"environment"`
	EnvironmentID string                `json:"environment_id"`
	State         string                `json:"state"`
	Match         *DeploymentResource   `json:"match"`
	Live          *DeploymentResource   `json:"live"`
	PromoteTo     []DeployFindPromotion `json:"promote_to"`
}

// DeployFindResult is GET /api/v1/deployments/find.
type DeployFindResult struct {
	Ref     string            `json:"ref"`
	Summary string            `json:"summary"`
	Entries []DeployFindEntry `json:"entries"`
}

// FindDeploys reports where a commit, "#PR", branch or message is live. app narrows to one app.
func (c *Client) FindDeploys(ctx context.Context, ref, app string) (DeployFindResult, error) {
	// ref: 8dd131b3f9f2
	q := url.Values{"ref": {ref}}
	if app != "" {
		q.Set("app", app)
	}
	return getJSON[DeployFindResult](ctx, c, "/api/v1/deployments/find?"+q.Encode())
}
