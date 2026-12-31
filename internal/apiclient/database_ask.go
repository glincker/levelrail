package apiclient

import (
	"context"
	"net/http"
)

// DatabaseAskStatus is GET and PUT /api/v1/databases/{name}/ask.
type DatabaseAskStatus struct {
	Enabled          bool     `json:"enabled"`
	DatabaseEnabled  bool     `json:"database_enabled"`
	Configured       bool     `json:"configured"`
	Supported        bool     `json:"supported"`
	Provider         string   `json:"provider,omitempty"`
	Model            string   `json:"model,omitempty"`
	Sends            []string `json:"sends"`
	MaxQuestionChars int      `json:"max_question_chars"`
}

// DatabaseAskAnswer is POST /api/v1/databases/{name}/ask; SQL is set only when Reason is "run".
type DatabaseAskAnswer struct {
	Reason    string `json:"reason"`
	SQL       string `json:"sql,omitempty"`
	Message   string `json:"message,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Tables    int    `json:"tables"`
	Truncated bool   `json:"truncated"`
}

func databaseAskPath(name string) string {
	return "/api/v1/databases/" + PathEscape(name) + "/ask"
}

// GetDatabaseAskStatus reads both switches and what a question would send.
func (c *Client) GetDatabaseAskStatus(ctx context.Context, name string) (DatabaseAskStatus, error) {
	return getJSON[DatabaseAskStatus](ctx, c, databaseAskPath(name))
}

// SetDatabaseAsk turns one database's opt in on or off.
func (c *Client) SetDatabaseAsk(ctx context.Context, name string, enabled bool) (DatabaseAskStatus, error) {
	var out DatabaseAskStatus
	err := c.do(ctx, http.MethodPut, databaseAskPath(name), map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// AskDatabase turns a question into SQL. The server never runs it.
func (c *Client) AskDatabase(ctx context.Context, name, question string) (DatabaseAskAnswer, error) {
	var out DatabaseAskAnswer
	err := c.do(ctx, http.MethodPost, databaseAskPath(name), map[string]string{"question": question}, &out)
	return out, err
}
