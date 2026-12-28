package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// DatabaseLinkLogin is how an app's link to a database authenticates.
type DatabaseLinkLogin struct {
	App       string   `json:"app"`
	Database  string   `json:"database"`
	Supported bool     `json:"supported"`
	Reason    string   `json:"reason,omitempty"`
	Role      string   `json:"role"`
	Preset    string   `json:"preset"`
	EnvVars   []string `json:"env_vars"`
	Current   string   `json:"current,omitempty"`
}

func linkLoginQuery(database, app, preset string) string {
	// ref: a4bed96ad57c
	q := url.Values{"app": {app}}
	if preset != "" {
		q.Set("preset", preset)
	}
	return dbPath(database, "/links/login") + "?" + q.Encode()
}

// PlanDatabaseLinkLogin reads whether an app can get its own login.
func (c *Client) PlanDatabaseLinkLogin(ctx context.Context, database, app, preset string) (DatabaseLinkLogin, error) {
	return getJSON[DatabaseLinkLogin](ctx, c, linkLoginQuery(database, app, preset))
}

// SetDatabaseLinkLogin gives the app its own login and redeploys it.
func (c *Client) SetDatabaseLinkLogin(ctx context.Context, database, app, preset string) (DatabaseLinkLogin, error) {
	var out DatabaseLinkLogin
	err := c.do(ctx, http.MethodPost, dbPath(database, "/links/login"), map[string]string{"app": app, "preset": preset}, &out)
	return out, err
}

// UndoDatabaseLinkLogin points the app back at the database owner.
func (c *Client) UndoDatabaseLinkLogin(ctx context.Context, database, app string) (DatabaseLinkLogin, error) {
	var out DatabaseLinkLogin
	err := c.do(ctx, http.MethodDelete, linkLoginQuery(database, app, ""), nil, &out)
	return out, err
}
