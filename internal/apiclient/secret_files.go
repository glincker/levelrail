package apiclient

import (
	"context"
	"net/http"
)

// SecretFiles lists the variables an app receives as files, names only.
type SecretFiles struct {
	Keys     []string `json:"keys"`
	MountDir string   `json:"mount_dir"`
}

// ListSecretFiles calls GET /api/v1/apps/{name}/secret-files.
func (c *Client) ListSecretFiles(ctx context.Context, name string) (SecretFiles, error) {
	// ref: 0a75ed431359
	return getJSON[SecretFiles](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/secret-files")
}

// SetSecretDelivery calls PUT /api/v1/apps/{name}/secrets/{key}/delivery.
func (c *Client) SetSecretDelivery(ctx context.Context, name, key string, file bool) error {
	body := struct {
		File bool `json:"file"`
	}{File: file}
	return c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/secrets/"+PathEscape(key)+"/delivery", body, nil)
}
