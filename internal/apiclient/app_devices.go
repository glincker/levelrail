package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppDevice is one admin granted device.
type AppDevice struct {
	Path      string `json:"path"`
	Class     string `json:"class"`
	GrantedBy string `json:"granted_by"`
	CreatedAt string `json:"created_at"`
	Active    bool   `json:"active"`
	// Reason says why a granted device is not being applied.
	Reason string `json:"reason,omitempty"`
	// StillAttached is a revoked device a container has not given up yet.
	StillAttached bool `json:"still_attached,omitempty"`
}

// AppDevices matches internal/api's appDevicesResource.
type AppDevices struct {
	App       string      `json:"app"`
	Devices   []AppDevice `json:"devices"`
	Supported bool        `json:"supported"`
}

func appDevicesPath(name string) string {
	// ref: 3531b63ca323
	return "/api/v1/apps/" + url.PathEscape(name) + "/devices"
}

// ListAppDevices reads the app's granted devices.
func (c *Client) ListAppDevices(ctx context.Context, name string) (AppDevices, error) {
	return getJSON[AppDevices](ctx, c, appDevicesPath(name))
}

// GrantAppDevice gives the app a device; instance admin only.
func (c *Client) GrantAppDevice(ctx context.Context, name, path string) (AppDevices, error) {
	var out AppDevices
	err := c.do(ctx, http.MethodPut, appDevicesPath(name), map[string]string{"path": path}, &out)
	return out, err
}

// RevokeAppDevice takes a device away; instance admin only.
func (c *Client) RevokeAppDevice(ctx context.Context, name, path string) (AppDevices, error) {
	var out AppDevices
	err := c.do(ctx, http.MethodDelete, appDevicesPath(name)+"?path="+url.QueryEscape(path), nil, &out)
	return out, err
}
