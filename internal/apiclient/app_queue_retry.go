package apiclient

import (
	"context"
	"net/http"
)

// AppQueueRetryRequest asks to retry one failed job, or all of a queue's up to the server's cap.
type AppQueueRetryRequest struct {
	JobID   string `json:"job_id,omitempty"`
	All     bool   `json:"all,omitempty"`
	Prefix  string `json:"prefix,omitempty"`
	Preview bool   `json:"preview,omitempty"`
}

// AppQueueRetry is the command that retries the jobs, and the one-off run when it was started.
type AppQueueRetry struct {
	Preview       bool     `json:"preview"`
	RunID         string   `json:"run_id,omitempty"`
	Database      string   `json:"database"`
	Queue         string   `json:"queue"`
	Prefix        string   `json:"prefix"`
	All           bool     `json:"all"`
	Cap           int      `json:"cap"`
	ConnectionEnv []string `json:"connection_env"`
	Command       []string `json:"command"`
}

// RetryAppQueue calls POST /api/v1/apps/{name}/queues/{database}/{queue}/retry.
func (c *Client) RetryAppQueue(ctx context.Context, app, database, queue string, req AppQueueRetryRequest) (AppQueueRetry, error) {
	// ref: 1cb548e78115
	var out AppQueueRetry
	path := "/api/v1/apps/" + PathEscape(app) + "/queues/" + PathEscape(database) + "/" + PathEscape(queue) + "/retry"
	err := c.do(ctx, http.MethodPost, path, req, &out)
	return out, err
}
