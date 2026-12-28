package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ServerKey is one authorized key fingerprint.
type ServerKey struct {
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment,omitempty"`
	FirstSeen   string `json:"first_seen,omitempty"`
}

// ServerAccount is one login of a server.
type ServerAccount struct {
	Name      string      `json:"name"`
	UID       int         `json:"uid"`
	Shell     string      `json:"shell"`
	Admin     bool        `json:"admin"`
	FirstSeen string      `json:"first_seen,omitempty"`
	Keys      []ServerKey `json:"keys"`
}

// AccountUndo is a removal that reverts at Deadline unless confirmed.
type AccountUndo struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Kind     string `json:"kind"`
	Deadline string `json:"deadline"`
}

// ServerAccounts matches internal/api's serverAccountsResource.
type ServerAccounts struct {
	Supported bool            `json:"supported"`
	Accounts  []ServerAccount `json:"accounts"`
	Pending   []AccountUndo   `json:"pending"`
}

// AccountAction is one change to a server login.
type AccountAction struct {
	Action      string `json:"action"`
	Username    string `json:"username,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	UndoID      string `json:"undo_id,omitempty"`
}

func accountsPath(nodeID string) string {
	// ref: f25d20eb6e0d
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/accounts"
}

// ListServerAccounts reads the logins of a server.
func (c *Client) ListServerAccounts(ctx context.Context, nodeID string) (ServerAccounts, error) {
	return getJSON[ServerAccounts](ctx, c, accountsPath(nodeID))
}

// ActOnServerAccount removes, locks, confirms or reverts.
func (c *Client) ActOnServerAccount(ctx context.Context, nodeID string, action AccountAction) (ServerAccounts, error) {
	var out ServerAccounts
	err := c.do(ctx, http.MethodPost, accountsPath(nodeID)+"/actions", action, &out)
	return out, err
}
