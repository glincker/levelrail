package apiclient

import (
	"context"
	"net/http"
)

// AppBrokerRoute mirrors one credential broker route. It names a secret, never a value.
type AppBrokerRoute struct {
	Name        string `json:"name"`
	Upstream    string `json:"upstream"`
	Header      string `json:"header"`
	ValuePrefix string `json:"value_prefix,omitempty"`
	SecretName  string `json:"stored_key"`
	BaseURLEnv  string `json:"base_url_env,omitempty"`
	KeyEnv      string `json:"key_env,omitempty"`
}

// AppBrokerList is GET /api/v1/apps/{name}/credential-brokers.
type AppBrokerList struct {
	AppName string           `json:"app_name"`
	Routes  []AppBrokerRoute `json:"routes"`
}

// ListAppBrokers calls GET /api/v1/apps/{name}/credential-brokers.
func (c *Client) ListAppBrokers(ctx context.Context, name string) (AppBrokerList, error) {
	// ref: bc74052fd5ef
	var out AppBrokerList
	err := c.do(ctx, http.MethodGet, "/api/v1/apps/"+PathEscape(name)+"/credential-brokers", nil, &out)
	return out, err
}

// SetAppBroker calls PUT /api/v1/apps/{name}/credential-brokers.
func (c *Client) SetAppBroker(ctx context.Context, name string, req AppBrokerRoute) (AppBrokerRoute, error) {
	var out AppBrokerRoute
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/credential-brokers", req, &out)
	return out, err
}

// DeleteAppBroker calls DELETE /api/v1/apps/{name}/credential-brokers/{route}.
func (c *Client) DeleteAppBroker(ctx context.Context, name, route string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/apps/"+PathEscape(name)+"/credential-brokers/"+PathEscape(route), nil, nil)
}
