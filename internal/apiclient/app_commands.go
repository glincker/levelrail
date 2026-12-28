package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AppCommandResource is a saved command of one app. Command is empty when the caller may not run it.
type AppCommandResource struct {
	Name       string `json:"name"`
	Command    string `json:"command,omitempty"`
	Confirm    bool   `json:"confirm"`
	RunAbility string `json:"run_ability"`
	CanRun     bool   `json:"can_run"`
}

// AppCommandRunResource is one finished run of a saved command.
type AppCommandRunResource struct {
	ID         string    `json:"id"`
	Actor      string    `json:"actor,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	ExitCode   int       `json:"exit_code"`
	Output     string    `json:"output"`
	Error      string    `json:"error,omitempty"`
}

// AppCommandRequest saves a command; a nil Confirm means confirmation is required.
type AppCommandRequest struct {
	Command    string `json:"command"`
	Confirm    *bool  `json:"confirm,omitempty"`
	RunAbility string `json:"run_ability,omitempty"`
}

func appCommandPath(app, name string) string {
	// ref: 5217f955f343
	p := "/api/v1/apps/" + PathEscape(app) + "/commands"
	if name != "" {
		p += "/" + PathEscape(name)
	}
	return p
}

// ListAppCommands calls GET /api/v1/apps/{name}/commands.
func (c *Client) ListAppCommands(ctx context.Context, app string) ([]AppCommandResource, error) {
	return getJSON[[]AppCommandResource](ctx, c, appCommandPath(app, ""))
}

// SaveAppCommand calls PUT /api/v1/apps/{name}/commands/{command}.
func (c *Client) SaveAppCommand(ctx context.Context, app, name string, req AppCommandRequest) (AppCommandResource, error) {
	var out AppCommandResource
	err := c.do(ctx, http.MethodPut, appCommandPath(app, name), req, &out)
	return out, err
}

// DeleteAppCommand calls DELETE /api/v1/apps/{name}/commands/{command}.
func (c *Client) DeleteAppCommand(ctx context.Context, app, name string) error {
	return c.do(ctx, http.MethodDelete, appCommandPath(app, name), nil, nil)
}

// RunAppCommand calls POST .../commands/{command}/run; confirm must repeat the name when the command asks.
func (c *Client) RunAppCommand(ctx context.Context, app, name, confirm string) (AppCommandRunResource, error) {
	var out AppCommandRunResource
	err := c.do(ctx, http.MethodPost, appCommandPath(app, name)+"/run", map[string]string{"confirm": confirm}, &out)
	return out, err
}

// ListAppCommandRuns calls GET .../commands/{command}/runs.
func (c *Client) ListAppCommandRuns(ctx context.Context, app, name string) ([]AppCommandRunResource, error) {
	return getJSON[[]AppCommandRunResource](ctx, c, appCommandPath(app, name)+"/runs")
}
