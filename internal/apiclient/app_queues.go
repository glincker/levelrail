package apiclient

import (
	"context"
	"net/url"
)

// AppQueues lists the job queues of an app's linked Redis family databases.
type AppQueues struct {
	Databases []AppQueuesDatabase `json:"databases"`
}

// AppQueuesDatabase is one database: State says how it could be read.
type AppQueuesDatabase struct {
	Name          string     `json:"name"`
	Engine        string     `json:"engine,omitempty"`
	State         string     `json:"state"`
	ReadAt        string     `json:"read_at,omitempty"`
	NextCursor    string     `json:"next_cursor,omitempty"`
	DetailsHidden bool       `json:"details_hidden"`
	Queues        []AppQueue `json:"queues"`
}

// AppQueue is one queue. A nil number is unknown, never zero.
type AppQueue struct {
	Name                 string `json:"name"`
	Prefix               string `json:"prefix"`
	Waiting              *int64 `json:"waiting"`
	Active               *int64 `json:"active"`
	Delayed              *int64 `json:"delayed"`
	Failed               *int64 `json:"failed"`
	WaitingChildren      *int64 `json:"waiting_children"`
	KeptCompleted        *int64 `json:"kept_completed"`
	Paused               *bool  `json:"paused"`
	OldestWaitingSeconds *int64 `json:"oldest_waiting_seconds"`
	Workers              *int64 `json:"workers"`
	Status               string `json:"status,omitempty"`
}

// AppQueueFailures are the newest failed jobs of one queue.
type AppQueueFailures struct {
	Database      string            `json:"database"`
	Queue         string            `json:"queue"`
	Prefix        string            `json:"prefix"`
	State         string            `json:"state"`
	DetailsHidden bool              `json:"details_hidden"`
	Jobs          []AppQueueFailure `json:"jobs"`
}

// AppQueueFailure is one failed job, without its data.
type AppQueueFailure struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Attempts *int64 `json:"attempts"`
	FailedAt string `json:"failed_at,omitempty"`
}

// AppQueues calls GET /api/v1/apps/{name}/queues. database and cursor may be empty.
func (c *Client) AppQueues(ctx context.Context, app, database, cursor string) (AppQueues, error) {
	// ref: 5411fc4cd8b1
	q := url.Values{}
	if database != "" {
		q.Set("database", database)
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	path := "/api/v1/apps/" + PathEscape(app) + "/queues"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[AppQueues](ctx, c, path)
}

// AppQueueFailures calls GET /api/v1/apps/{name}/queues/{database}/{queue}/failed.
func (c *Client) AppQueueFailures(ctx context.Context, app, database, queue, prefix string) (AppQueueFailures, error) {
	path := "/api/v1/apps/" + PathEscape(app) + "/queues/" + PathEscape(database) + "/" + PathEscape(queue) + "/failed"
	if prefix != "" {
		path += "?prefix=" + url.QueryEscape(prefix)
	}
	return getJSON[AppQueueFailures](ctx, c, path)
}
