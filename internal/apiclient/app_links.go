package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// AppLink is one operator link on an app.
type AppLink struct {
	ID        int64  `json:"id"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	Position  int    `json:"position"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

// AppLinks is the links of one app and the most it can hold.
type AppLinks struct {
	App   string    `json:"app"`
	Links []AppLink `json:"links"`
	Max   int       `json:"max"`
}

func appLinksPath(name string) string { return "/api/v1/apps/" + url.PathEscape(name) + "/links" }

// ListAppLinks reads the app's links.
func (c *Client) ListAppLinks(ctx context.Context, name string) (AppLinks, error) {
	// ref: 4888f6f66662
	return getJSON[AppLinks](ctx, c, appLinksPath(name))
}

// AddAppLink adds an https link to the app.
func (c *Client) AddAppLink(ctx context.Context, name, label, link string) (AppLinks, error) {
	var out AppLinks
	err := c.do(ctx, http.MethodPost, appLinksPath(name), map[string]string{"label": label, "url": link}, &out)
	return out, err
}

// RemoveAppLink removes one link by id.
func (c *Client) RemoveAppLink(ctx context.Context, name string, id int64) (AppLinks, error) {
	var out AppLinks
	err := c.do(ctx, http.MethodDelete, appLinksPath(name)+"/"+strconv.FormatInt(id, 10), nil, &out)
	return out, err
}
