package apiclient

import (
	"context"
	"net/http"
)

// CommitterNotify says whether the pusher of a failed deploy is mailed.
type CommitterNotify struct {
	Enabled bool `json:"enabled"`
}

func committerNotifyPath(app string) string {
	// ref: 43bd6f5ab15a
	return "/api/v1/apps/" + PathEscape(app) + "/committer-notify"
}

// GetCommitterNotify calls GET /api/v1/apps/{name}/committer-notify.
func (c *Client) GetCommitterNotify(ctx context.Context, app string) (CommitterNotify, error) {
	return getJSON[CommitterNotify](ctx, c, committerNotifyPath(app))
}

// SetCommitterNotify calls PUT /api/v1/apps/{name}/committer-notify.
func (c *Client) SetCommitterNotify(ctx context.Context, app string, on bool) (CommitterNotify, error) {
	var out CommitterNotify
	err := c.do(ctx, http.MethodPut, committerNotifyPath(app), CommitterNotify{Enabled: on}, &out)
	return out, err
}
