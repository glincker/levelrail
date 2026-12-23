package apiclient

import "context"

// ProjectGroupResource mirrors GET /api/v1/projects/{id}/groups entries.
type ProjectGroupResource struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	Members  []struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"members"`
}

// ListProjectGroups returns the shared folders of one project.
func (c *Client) ListProjectGroups(ctx context.Context, projectID string) ([]ProjectGroupResource, error) {
	// ref: a383fbab4252
	out, err := getJSON[struct {
		Groups []ProjectGroupResource `json:"groups"`
	}](ctx, c, "/api/v1/projects/"+PathEscape(projectID)+"/groups")
	return out.Groups, err
}
