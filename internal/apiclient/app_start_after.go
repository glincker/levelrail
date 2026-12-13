package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// StartAfterEntry is one app or database an app starts after.
type StartAfterEntry struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	State  string `json:"state,omitempty"`
	Engine string `json:"engine,omitempty"`
}

// AppStartAfter matches internal/api's startAfterResource.
type AppStartAfter struct {
	App            string            `json:"app"`
	StartAfter     []StartAfterEntry `json:"start_after"`
	TimeoutSeconds int               `json:"timeout_seconds"`
}

func startAfterPath(name string) string {
	// ref: bf12af9e40ff
	return "/api/v1/apps/" + url.PathEscape(name) + "/start-after"
}

// GetAppStartAfter reads what the app starts after.
func (c *Client) GetAppStartAfter(ctx context.Context, name string) (AppStartAfter, error) {
	return getJSON[AppStartAfter](ctx, c, startAfterPath(name))
}

// SetAppStartAfter replaces the list; an empty list clears it.
func (c *Client) SetAppStartAfter(ctx context.Context, name string, refs []string) (AppStartAfter, error) {
	var out AppStartAfter
	if refs == nil {
		refs = []string{}
	}
	err := c.do(ctx, http.MethodPut, startAfterPath(name), map[string]any{"start_after": refs}, &out)
	return out, err
}

// StartOrder is GET /api/v1/start-order.
type StartOrder struct {
	Stages [][]string `json:"stages"`
}

// GetStartOrder returns the install wide boot order.
func (c *Client) GetStartOrder(ctx context.Context) (StartOrder, error) {
	return getJSON[StartOrder](ctx, c, "/api/v1/start-order")
}
