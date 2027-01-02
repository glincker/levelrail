package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// WebhookInboxHook matches internal/api's webhookInboxHookResource.
type WebhookInboxHook struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	TargetPath string `json:"target_path"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"created_at"`
	// URLPath is set only in the create response.
	URLPath     string               `json:"url_path,omitempty"`
	LastRefusal *WebhookInboxRefusal `json:"last_refusal,omitempty"`
}

// WebhookInboxRefusal says why a sender was last turned away.
type WebhookInboxRefusal struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
	At     string `json:"at"`
}

// WebhookInboxTestResult is the app's answer to a signed sample.
type WebhookInboxTestResult struct {
	Delivered  bool   `json:"delivered"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

// WebhookInboxHookInput creates or changes a hook.
type WebhookInboxHookInput struct {
	Name       string `json:"name,omitempty"`
	Mode       string `json:"mode,omitempty"`
	TargetPath string `json:"target_path,omitempty"`
	Enabled    *bool  `json:"enabled,omitempty"`
	Secret     string `json:"secret,omitempty"`
}

// WebhookInboxDelivery is one stored webhook; Headers and Body are masked and only on a single read.
type WebhookInboxDelivery struct {
	ID          string              `json:"id"`
	Status      string              `json:"status"`
	Size        int64               `json:"size"`
	Attempts    int                 `json:"attempts"`
	LastStatus  int                 `json:"last_status,omitempty"`
	LastError   string              `json:"last_error,omitempty"`
	ReceivedAt  string              `json:"received_at"`
	DeliveredAt string              `json:"delivered_at,omitempty"`
	Headers     map[string][]string `json:"headers,omitempty"`
	Body        string              `json:"body,omitempty"`
	Binary      bool                `json:"binary,omitempty"`
}

func webhookInboxPath(app string) string {
	// ref: 7739657a0c20
	return "/api/v1/apps/" + url.PathEscape(app) + "/inbox"
}

func webhookInboxHookPath(app, id string) string {
	return webhookInboxPath(app) + "/" + url.PathEscape(id)
}

// ListWebhookInboxHooks lists the inbox hooks of an app.
func (c *Client) ListWebhookInboxHooks(ctx context.Context, app string) ([]WebhookInboxHook, error) {
	return getJSON[[]WebhookInboxHook](ctx, c, webhookInboxPath(app))
}

// CreateWebhookInboxHook creates a hook; only this response carries the address.
func (c *Client) CreateWebhookInboxHook(ctx context.Context, app string, in WebhookInboxHookInput) (WebhookInboxHook, error) {
	var out WebhookInboxHook
	err := c.do(ctx, http.MethodPost, webhookInboxPath(app), in, &out)
	return out, err
}

// UpdateWebhookInboxHook changes a hook.
func (c *Client) UpdateWebhookInboxHook(ctx context.Context, app, id string, in WebhookInboxHookInput) (WebhookInboxHook, error) {
	var out WebhookInboxHook
	err := c.do(ctx, http.MethodPut, webhookInboxHookPath(app, id), in, &out)
	return out, err
}

// DeleteWebhookInboxHook removes a hook and what it stored.
func (c *Client) DeleteWebhookInboxHook(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodDelete, webhookInboxHookPath(app, id), nil, nil)
}

// TestWebhookInboxHook sends a signed sample to the app.
func (c *Client) TestWebhookInboxHook(ctx context.Context, app, id string) (WebhookInboxTestResult, error) {
	var out WebhookInboxTestResult
	err := c.do(ctx, http.MethodPost, webhookInboxHookPath(app, id)+"/test", nil, &out)
	return out, err
}

// ListWebhookInboxDeliveries lists the stored webhooks of a hook.
func (c *Client) ListWebhookInboxDeliveries(ctx context.Context, app, id string) ([]WebhookInboxDelivery, error) {
	return getJSON[[]WebhookInboxDelivery](ctx, c, webhookInboxHookPath(app, id)+"/deliveries")
}

// GetWebhookInboxDelivery reads one stored webhook with masked content.
func (c *Client) GetWebhookInboxDelivery(ctx context.Context, app, id, delivery string) (WebhookInboxDelivery, error) {
	return getJSON[WebhookInboxDelivery](ctx, c, webhookInboxHookPath(app, id)+"/deliveries/"+url.PathEscape(delivery))
}

// ReplayWebhookInboxDelivery sends a stored webhook to the app again.
func (c *Client) ReplayWebhookInboxDelivery(ctx context.Context, app, id, delivery string) (WebhookInboxDelivery, error) {
	var out WebhookInboxDelivery
	err := c.do(ctx, http.MethodPost, webhookInboxHookPath(app, id)+"/deliveries/"+url.PathEscape(delivery)+"/replay", nil, &out)
	return out, err
}
