package apiclient

import (
	"context"
	"net/http"
)

// ProjectServiceNode is one app or database of a project's service graph.
type ProjectServiceNode struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Health struct {
		Label   string `json:"label"`
		Variant string `json:"variant"`
	} `json:"health"`
	Replicas int      `json:"replicas"`
	DNSNames []string `json:"dns_names"`
}

// ProjectServiceEdge links two services: start_after or env.
type ProjectServiceEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// ProjectServicesResource is GET /api/v1/projects/{id}/services.
type ProjectServicesResource struct {
	Nodes []ProjectServiceNode `json:"nodes"`
	Edges []ProjectServiceEdge `json:"edges"`
}

// ProjectPlanStep is one ordered step of a project deploy or rollback.
type ProjectPlanStep struct {
	Ref    string `json:"ref"`
	Level  int    `json:"level"`
	Action string `json:"action"`
	// Changes is set on a dry run: image, env key and port differences, names only.
	Changes *ProjectStepChanges `json:"changes,omitempty"`
}

// ProjectValueChange is a before and after of one non secret field.
type ProjectValueChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ProjectStepChanges is what deploying one service would change.
type ProjectStepChanges struct {
	Image      *ProjectValueChange `json:"image,omitempty"`
	Ports      *ProjectValueChange `json:"ports,omitempty"`
	EnvAdded   []string            `json:"env_added,omitempty"`
	EnvRemoved []string            `json:"env_removed,omitempty"`
	EnvChanged []string            `json:"env_changed,omitempty"`
}

// ProjectOutcome is one step result of an applied run.
type ProjectOutcome struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// ProjectRunResult is what an applied project deploy or rollback did.
type ProjectRunResult struct {
	Steps      []ProjectOutcome `json:"steps"`
	Failed     string           `json:"failed,omitempty"`
	RolledBack []string         `json:"rolled_back,omitempty"`
	OK         bool             `json:"ok"`
}

// ProjectRunResource is the plan plus, when applied, the result.
type ProjectRunResource struct {
	Plan   []ProjectPlanStep `json:"plan"`
	Result *ProjectRunResult `json:"result,omitempty"`
	DryRun bool              `json:"dry_run"`
}

// GetProjectServices calls GET /api/v1/projects/{id}/services.
func (c *Client) GetProjectServices(ctx context.Context, id string) (ProjectServicesResource, error) {
	// ref: fcb6d619ef44
	return getJSON[ProjectServicesResource](ctx, c, "/api/v1/projects/"+PathEscape(id)+"/services")
}

// RunProjectAction calls POST /api/v1/projects/{id}/deploy or /rollback; apply false returns the plan only.
func (c *Client) RunProjectAction(ctx context.Context, id, action string, apply bool) (ProjectRunResource, error) {
	var out ProjectRunResource
	body := map[string]bool{"apply": apply}
	err := c.do(ctx, http.MethodPost, "/api/v1/projects/"+PathEscape(id)+"/"+action, body, &out)
	return out, err
}
