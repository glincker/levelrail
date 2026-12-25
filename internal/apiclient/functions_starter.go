package apiclient

import (
	"context"
	"net/http"
)

// FunctionStarterUpload is a built-in starter stored as an upload, ready to build by Upload.Hash.
type FunctionStarterUpload struct {
	Starter     string       `json:"starter"`
	RequiredEnv []string     `json:"required_env"`
	Upload      SourceUpload `json:"upload"`
}

// StageFunctionStarter calls POST /api/v1/functions/{name}/starter.
func (c *Client) StageFunctionStarter(ctx context.Context, name, starter string) (FunctionStarterUpload, error) {
	// ref: a45c50712174
	var out FunctionStarterUpload
	err := c.do(ctx, http.MethodPost, "/api/v1/functions/"+PathEscape(name)+"/starter", map[string]string{"starter": starter}, &out)
	return out, err
}
