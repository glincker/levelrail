package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppRefTarget is an app that can be referenced from another.
type AppRefTarget struct {
	App         string `json:"app"`
	URL         string `json:"url,omitempty"`
	InternalURL string `json:"internal_url,omitempty"`
}

// AppRefUse is one reference an app holds.
type AppRefUse struct {
	Key   string `json:"key"`
	App   string `json:"app"`
	Field string `json:"field"`
	Value string `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// AppRefs mirrors internal/api's appRefsResponse.
type AppRefs struct {
	Targets []AppRefTarget `json:"targets"`
	Refs    []AppRefUse    `json:"refs"`
}

// ListAppRefs lists an app's references and what it could reference.
func (c *Client) ListAppRefs(ctx context.Context, app string) (AppRefs, error) {
	// ref: b815efe88dcc
	return getJSON[AppRefs](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/env/app-refs")
}

// SetAppRefVar stores a plain variable holding a reference token.
func (c *Client) SetAppRefVar(ctx context.Context, app, key, token string) error {
	body := struct {
		Set map[string]string `json:"set"`
	}{map[string]string{key: token}}
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+url.PathEscape(app)+"/env", body, nil)
}
