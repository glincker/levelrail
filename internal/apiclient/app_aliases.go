package apiclient

import (
	"context"
	"net/http"
)

// AppAliases is the extra DNS names an app answers to on its private networks.
type AppAliases struct {
	Aliases []string `json:"aliases"`
}

func appAliasesPath(name string) string {
	// ref: ea00a02b3b76
	return "/api/v1/apps/" + PathEscape(name) + "/aliases"
}

// GetAppAliases calls GET /api/v1/apps/{name}/aliases.
func (c *Client) GetAppAliases(ctx context.Context, name string) (AppAliases, error) {
	return getJSON[AppAliases](ctx, c, appAliasesPath(name))
}

// SetAppAliases calls PUT /api/v1/apps/{name}/aliases and replaces the whole list.
func (c *Client) SetAppAliases(ctx context.Context, name string, aliases []string) (AppAliases, error) {
	var out AppAliases
	err := c.do(ctx, http.MethodPut, appAliasesPath(name), AppAliases{Aliases: aliases}, &out)
	return out, err
}
