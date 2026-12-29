package apiclient

import (
	"context"
	"net/http"
)

// SetDeployNote calls PUT /api/v1/apps/{name}/deploys/{deployId}/note; an empty note clears it.
func (c *Client) SetDeployNote(ctx context.Context, appName, deployID, note string) (DeployAttemptResource, error) {
	// ref: 49b59cd0ccf8
	var out DeployAttemptResource
	body := struct {
		Note string `json:"note"`
	}{note}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(appName)+"/deploys/"+PathEscape(deployID)+"/note", body, &out)
	return out, err
}
