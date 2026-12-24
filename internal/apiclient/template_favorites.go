package apiclient

import (
	"context"
	"net/http"
)

const templateFavoritesPath = "/api/v1/me/preferences/template-favorites"

// TemplateFavorites is your own starred and recently used template ids, newest recent first.
type TemplateFavorites struct {
	Favorites []string `json:"favorites"`
	Recent    []string `json:"recent"`
}

// GetTemplateFavorites calls GET /api/v1/me/preferences/template-favorites.
func (c *Client) GetTemplateFavorites(ctx context.Context) (TemplateFavorites, error) {
	// ref: f4e6d84b1ec2
	return getJSON[TemplateFavorites](ctx, c, templateFavoritesPath)
}

// SetTemplateFavorites calls PUT /api/v1/me/preferences/template-favorites, replacing both lists.
func (c *Client) SetTemplateFavorites(ctx context.Context, doc TemplateFavorites) (TemplateFavorites, error) {
	var out TemplateFavorites
	err := c.do(ctx, http.MethodPut, templateFavoritesPath, doc, &out)
	return out, err
}
