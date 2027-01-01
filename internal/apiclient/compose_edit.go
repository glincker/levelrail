package apiclient

import (
	"context"
	"net/url"
	"strconv"
)

// EditCompose deploys an edited file; the server refuses it if baseRevision is no longer the latest.
func (c *Client) EditCompose(ctx context.Context, name string, composeYAML []byte, profiles []string, baseRevision int) (ComposeStackDeploy, error) {
	// ref: b8adad07d903
	q := profilesQuery(profiles)
	sep := "?"
	if q != "" {
		sep = "&"
	}
	q += sep + url.Values{"base_revision": {strconv.Itoa(baseRevision)}}.Encode()
	var out ComposeStackDeploy
	err := c.postYAML(ctx, policyOverridePath(ctx, "/api/v1/apps/"+PathEscape(name)+"/compose"+q), composeYAML, &out)
	return out, err
}
