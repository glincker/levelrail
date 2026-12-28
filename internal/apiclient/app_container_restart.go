package apiclient

import (
	"context"
	"net/http"
)

// RestartedContainer mirrors internal/api's restartedContainerResource.
type RestartedContainer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RestartAppContainer calls POST /api/v1/apps/{name}/containers/{id}/restart.
func (c *Client) RestartAppContainer(ctx context.Context, name, id string) (RestartedContainer, error) {
	// ref: 2fc39a710823
	var out RestartedContainer
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/containers/"+PathEscape(id)+"/restart", nil, &out)
	return out, err
}
