package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AppLogin is a new app database's owner login; the password is returned once.
type AppLogin struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

// CreateAppLogin calls POST /api/v1/databases/{name}/app-logins: a new database and its owner.
func (c *Client) CreateAppLogin(ctx context.Context, database, login string) (AppLogin, error) {
	// ref: e1f251236a56
	var out AppLogin
	err := c.do(ctx, http.MethodPost, dbPath(database, "/app-logins"), map[string]string{"name": login}, &out)
	return out, err
}

// DeleteAppLogin drops an app login and its data; the server requires confirm to equal login.
func (c *Client) DeleteAppLogin(ctx context.Context, database, login, confirm string) error {
	return c.del(ctx, dbPath(database, "/app-logins/"+PathEscape(login)+"?confirm="+url.QueryEscape(confirm)))
}
