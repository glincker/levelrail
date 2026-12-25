package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DeployCandidateRequest is the body of POST /api/v1/apps/{name}/candidate. Image and
// Ref are alternatives; both empty builds the connected branch.
type DeployCandidateRequest struct {
	Image          string `json:"image,omitempty"`
	Ref            string `json:"ref,omitempty"`
	TTLSeconds     int    `json:"ttl_seconds,omitempty"`
	OverrideFreeze bool   `json:"override_freeze,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
	// WithInitAndSidecars also runs the app's init containers and sidecars in the copy.
	WithInitAndSidecars bool `json:"with_init_and_sidecars,omitempty"`
}

// PromoteCandidateRequest is the body of POST /api/v1/apps/{name}/candidate/promote.
type PromoteCandidateRequest struct {
	Confirm        bool   `json:"confirm,omitempty"`
	OverrideFreeze bool   `json:"override_freeze,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
}

// DeployCandidate is a version of an app on trial at a private address.
type DeployCandidate struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	URL       string    `json:"url"`
	Image     string    `json:"image,omitempty"`
	Ref       string    `json:"ref,omitempty"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	Service   string    `json:"service"`
	DeployID  string    `json:"deploy_id,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// DeployCandidateState says whether an app can have a candidate and shows the current one.
type DeployCandidateState struct {
	App               string `json:"app"`
	Available         bool   `json:"available"`
	UnavailableReason string `json:"unavailable_reason,omitempty"`
	CanBuild          bool   `json:"can_build"`
	HasInitOrSidecars bool   `json:"has_init_or_sidecars"`
	// Static is true for a static site, which is built from Git and never from an image.
	Static bool `json:"static,omitempty"`
	// Services lists what the repository deploys together; each one has its own trial.
	Services  []DeployCandidateService `json:"services,omitempty"`
	Candidate *DeployCandidate         `json:"candidate,omitempty"`
	Notes     []string                 `json:"notes"`
}

// DeployCandidateService is one service of a repository that deploys several.
type DeployCandidateService struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	FromGit bool   `json:"from_git"`
	Active  bool   `json:"active"`
	Reason  string `json:"reason,omitempty"`
}

func candidatePath(app string) string { return "/api/v1/apps/" + PathEscape(app) + "/candidate" }

// GetDeployCandidate calls GET /api/v1/apps/{name}/candidate.
func (c *Client) GetDeployCandidate(ctx context.Context, app string) (DeployCandidateState, error) {
	return getJSON[DeployCandidateState](ctx, c, candidatePath(app))
}

// StartDeployCandidate calls POST /api/v1/apps/{name}/candidate.
func (c *Client) StartDeployCandidate(ctx context.Context, app string, req DeployCandidateRequest) (DeployCandidateState, error) {
	var out DeployCandidateState
	err := c.do(ctx, http.MethodPost, candidatePath(app), req, &out)
	return out, err
}

// PromoteDeployCandidate calls POST /api/v1/apps/{name}/candidate/promote.
func (c *Client) PromoteDeployCandidate(ctx context.Context, app string, req PromoteCandidateRequest) (DeployTriggerResult, error) {
	var out DeployTriggerResult
	err := c.do(ctx, http.MethodPost, candidatePath(app)+"/promote", req, &out)
	return out, err
}

// DiscardDeployCandidate calls DELETE /api/v1/apps/{name}/candidate.
func (c *Client) DiscardDeployCandidate(ctx context.Context, app string) (DeployCandidateState, error) {
	var out DeployCandidateState
	err := c.do(ctx, http.MethodDelete, candidatePath(app), nil, &out)
	return out, err
}
