package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// DatabaseExtension is one Postgres extension with its installed state.
type DatabaseExtension struct {
	Name             string `json:"name"`
	DefaultVersion   string `json:"default_version"`
	InstalledVersion string `json:"installed_version,omitempty"`
	Installed        bool   `json:"installed"`
	Comment          string `json:"comment,omitempty"`
}

// DatabaseExtensions is GET /api/v1/databases/{name}/extensions.
type DatabaseExtensions struct {
	Database   string              `json:"database"`
	Extensions []DatabaseExtension `json:"extensions"`
}

func databaseExtensionPath(name, ext string) string {
	// ref: 7bab5e7cbb5c
	p := "/api/v1/databases/" + url.PathEscape(name) + "/extensions"
	if ext != "" {
		p += "/" + url.PathEscape(ext)
	}
	return p
}

// ListDatabaseExtensions lists available and installed extensions.
func (c *Client) ListDatabaseExtensions(ctx context.Context, name string) (DatabaseExtensions, error) {
	return getJSON[DatabaseExtensions](ctx, c, databaseExtensionPath(name, ""))
}

// EnableDatabaseExtension installs an extension.
func (c *Client) EnableDatabaseExtension(ctx context.Context, name, ext string) (DatabaseExtension, error) {
	var out DatabaseExtension
	err := c.do(ctx, http.MethodPut, databaseExtensionPath(name, ext), nil, &out)
	return out, err
}

// DisableDatabaseExtension drops an extension; cascade also drops dependent objects.
func (c *Client) DisableDatabaseExtension(ctx context.Context, name, ext string, cascade bool) (DatabaseExtension, error) {
	var out DatabaseExtension
	p := databaseExtensionPath(name, ext)
	if cascade {
		p += "?cascade=true"
	}
	err := c.do(ctx, http.MethodDelete, p, nil, &out)
	return out, err
}
