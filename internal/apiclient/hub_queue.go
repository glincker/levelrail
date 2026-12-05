package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// HubBlocker says what a waiting hub row is blocked on.
type HubBlocker struct {
	Code     string     `json:"code"`
	Until    *time.Time `json:"until,omitempty"`
	DeployID string     `json:"deploy_id,omitempty"`
}

// HubQueueItem is one unfinished build, deploy or piece of pipeline work.
type HubQueueItem struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"`
	State      string      `json:"state"`
	App        string      `json:"app"`
	ProjectID  string      `json:"project_id,omitempty"`
	Title      string      `json:"title,omitempty"`
	Blocker    *HubBlocker `json:"blocker,omitempty"`
	Since      time.Time   `json:"since"`
	AgeSeconds int64       `json:"age_seconds"`
	RunnerID   string      `json:"runner_id,omitempty"`
	Runner     string      `json:"runner,omitempty"`
	DeployID   string      `json:"deploy_id,omitempty"`
	RunID      string      `json:"run_id,omitempty"`
	JobKey     string      `json:"job_key,omitempty"`
	CanCancel  bool        `json:"can_cancel"`
	CancelPath string      `json:"cancel_path,omitempty"`
}

// HubRunner is one builder or pipeline runner with its load.
type HubRunner struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Status        string     `json:"status"`
	Health        string     `json:"health"`
	Pressure      string     `json:"pressure"`
	SlotsUsed     int        `json:"slots_used"`
	SlotsTotal    int        `json:"slots_total"`
	BuildsWaiting int        `json:"builds_waiting"`
	PipelineJobs  int        `json:"pipeline_jobs"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
}

// HubQueue is the GET /api/v1/hub/queue response.
type HubQueue struct {
	GeneratedAt time.Time `json:"generated_at"`
	QueueState  string    `json:"queue_state"`
	Slots       struct {
		Used  int `json:"used"`
		Total int `json:"total"`
	} `json:"slots"`
	Running   int            `json:"running"`
	Waiting   int            `json:"waiting"`
	Blockers  map[string]int `json:"blockers"`
	Items     []HubQueueItem `json:"items"`
	Runners   []HubRunner    `json:"runners"`
	Truncated bool           `json:"truncated"`
}

// HubQueueQuery filters GET /api/v1/hub/queue.
type HubQueueQuery struct {
	App     string
	Kind    string
	State   string
	Blocker string
	Project string
}

// GetHubQueue calls GET /api/v1/hub/queue.
func (c *Client) GetHubQueue(ctx context.Context, q HubQueueQuery) (HubQueue, error) {
	// ref: 20459781f121
	v := url.Values{}
	for k, val := range map[string]string{"app": q.App, "kind": q.Kind, "state": q.State, "blocker": q.Blocker, "project": q.Project} {
		if val != "" {
			v.Set(k, val)
		}
	}
	path := "/api/v1/hub/queue"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	var out HubQueue
	return out, c.do(ctx, http.MethodGet, path, nil, &out)
}
