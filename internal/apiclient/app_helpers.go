package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// AppHelper mirrors internal/api's appHelperResource.
type AppHelper struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	Image        string `json:"image,omitempty"`
	Replica      int    `json:"replica"`
	State        string `json:"state"`
	ExitCode     *int   `json:"exit_code,omitempty"`
	OOMKilled    bool   `json:"oom_killed,omitempty"`
	RestartCount int    `json:"restart_count,omitempty"`
}

// HelperLogQuery picks one init step or sidecar; set exactly one of Init and Sidecar.
type HelperLogQuery struct {
	Init, Sidecar string
	Replica, Tail int
	Text          string
}

// QueryHelperLogs calls GET /api/v1/apps/{name}/logs?init= or ?sidecar=.
func (c *Client) QueryHelperLogs(ctx context.Context, name string, q HelperLogQuery) ([]LogEntryResource, error) {
	// ref: bbaf8f04621c
	query := url.Values{}
	if q.Init != "" {
		query.Set("init", q.Init)
	}
	if q.Sidecar != "" {
		query.Set("sidecar", q.Sidecar)
	}
	if q.Replica > 0 {
		query.Set("replica", strconv.Itoa(q.Replica))
	}
	if q.Tail > 0 {
		query.Set("limit", strconv.Itoa(q.Tail))
	}
	if q.Text != "" {
		query.Set("q", q.Text)
	}
	out, err := getJSON[logsResponse](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/logs?"+query.Encode())
	return out.Entries, err
}

// AppHelperSpec is one editable init step or sidecar; env values are write only.
type AppHelperSpec struct {
	Name    string            `json:"name"`
	Image   string            `json:"image,omitempty"`
	Command []string          `json:"command,omitempty"`
	Timeout string            `json:"timeout,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	KeepEnv []string          `json:"keep_env,omitempty"`
	EnvKeys []string          `json:"env_keys,omitempty"`
}

// AppHelpersConfig is the ordered helper list of one app.
type AppHelpersConfig struct {
	Init     []AppHelperSpec `json:"init"`
	Sidecars []AppHelperSpec `json:"sidecars"`
}

// GetAppHelpers calls GET /api/v1/apps/{name}/helpers.
func (c *Client) GetAppHelpers(ctx context.Context, name string) (AppHelpersConfig, error) {
	return getJSON[AppHelpersConfig](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/helpers")
}

// SetAppHelpers calls PUT /api/v1/apps/{name}/helpers, replacing both lists.
func (c *Client) SetAppHelpers(ctx context.Context, name string, cfg AppHelpersConfig) (AppHelpersConfig, error) {
	var out AppHelpersConfig
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/helpers", cfg, &out)
	return out, err
}
