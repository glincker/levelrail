package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppLANOpen is the temporary private-network opening of an app, or the preview of one.
type AppLANOpen struct {
	App            string              `json:"app"`
	Active         bool                `json:"active"`
	Available      bool                `json:"available"`
	Blocked        string              `json:"blocked,omitempty"`
	Reason         string              `json:"reason,omitempty"`
	URL            string              `json:"url,omitempty"`
	Address        string              `json:"address,omitempty"`
	HostPort       int                 `json:"host_port,omitempty"`
	ExpiresAt      string              `json:"expires_at,omitempty"`
	Ready          bool                `json:"ready"`
	Recreates      bool                `json:"recreates"`
	Changes        []AppExposureChange `json:"changes"`
	Warnings       []string            `json:"warnings,omitempty"`
	Unrestricted   bool                `json:"unrestricted"`
	NATReason      string              `json:"nat_reason,omitempty"`
	DefaultSeconds int                 `json:"default_seconds"`
	MaxSeconds     int                 `json:"max_seconds"`
	Restore        *AppLANOpenRestore  `json:"restore,omitempty"`
}

// AppLANOpenRestore is the exposure closing an opening puts back.
type AppLANOpenRestore struct {
	BindAddress    string          `json:"bind_address"`
	HostPort       *int            `json:"host_port,omitempty"`
	PublishedPorts []PublishedPort `json:"published_ports,omitempty"`
}

type appLANOpenRequest struct {
	For               string `json:"for,omitempty"`
	AllowUnrestricted bool   `json:"allow_unrestricted,omitempty"`
}

func lanOpenPath(name string) string { return "/api/v1/apps/" + url.PathEscape(name) + "/open-network" }

// GetAppLANOpen calls GET /api/v1/apps/{name}/open-network.
func (c *Client) GetAppLANOpen(ctx context.Context, name string) (AppLANOpen, error) {
	// ref: 0f3fd3e6d8f6
	var out AppLANOpen
	err := c.do(ctx, http.MethodGet, lanOpenPath(name), nil, &out)
	return out, err
}

// OpenAppLAN calls POST /api/v1/apps/{name}/open-network; an empty forDuration uses the server default.
func (c *Client) OpenAppLAN(ctx context.Context, name, forDuration string, allowUnrestricted bool) (AppLANOpen, error) {
	var out AppLANOpen
	err := c.do(ctx, http.MethodPost, lanOpenPath(name), appLANOpenRequest{For: forDuration, AllowUnrestricted: allowUnrestricted}, &out)
	return out, err
}

// CloseAppLAN calls DELETE /api/v1/apps/{name}/open-network.
func (c *Client) CloseAppLAN(ctx context.Context, name string) (AppLANOpen, error) {
	var out AppLANOpen
	err := c.do(ctx, http.MethodDelete, lanOpenPath(name), nil, &out)
	return out, err
}
