package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// InterruptedAction is one way out of a cut off move or restore. Risk is set when files may be missing afterwards.
type InterruptedAction struct {
	Action string `json:"action"`
	Text   string `json:"text"`
	Risk   string `json:"risk,omitempty"`
}

// InterruptedItem is one app move or volume restore that a control plane restart cut off, whose app is still stopped.
type InterruptedItem struct {
	ID          string              `json:"id"`
	Kind        string              `json:"kind"`
	App         string              `json:"app"`
	Volume      string              `json:"volume,omitempty"`
	Step        string              `json:"step,omitempty"`
	FromNode    string              `json:"from_node,omitempty"`
	ToNode      string              `json:"to_node,omitempty"`
	State       string              `json:"state"`
	Summary     string              `json:"summary"`
	WasStopped  bool                `json:"was_stopped"`
	BackupID    string              `json:"backup_id,omitempty"`
	CopyVolume  string              `json:"copy_volume,omitempty"`
	CopyTakenAt string              `json:"copy_taken_at,omitempty"`
	OtherCopies []string            `json:"other_copies,omitempty"`
	StartedAt   string              `json:"started_at"`
	NoticedAt   string              `json:"noticed_at"`
	Actions     []InterruptedAction `json:"actions"`
	PlanHash    string              `json:"plan_hash,omitempty"`
}

// InterruptedRun is the record of one decision being carried out.
type InterruptedRun struct {
	ID         string `json:"id"`
	Item       string `json:"item"`
	Action     string `json:"action"`
	State      string `json:"state"`
	Message    string `json:"message,omitempty"`
	MoveID     string `json:"move_id,omitempty"`
	RestoreID  string `json:"restore_id,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// InterruptedList is GET /api/v1/recovery/interrupted.
type InterruptedList struct {
	Items []InterruptedItem `json:"items"`
}

// InterruptedWork is GET /api/v1/apps/{name}/interrupted-work.
type InterruptedWork struct {
	App   string            `json:"app"`
	Items []InterruptedItem `json:"items"`
	Busy  bool              `json:"busy"`
	Run   *InterruptedRun   `json:"run,omitempty"`
}

// ResolveInterruptedRequest confirms the item that PlanHash was shown for.
type ResolveInterruptedRequest struct {
	ID           string `json:"id"`
	Action       string `json:"action"`
	PlanHash     string `json:"plan_hash"`
	LeaveStopped bool   `json:"leave_stopped,omitempty"`
}

// ListInterruptedWork returns the cut off work of every app the caller can see.
func (c *Client) ListInterruptedWork(ctx context.Context) (InterruptedList, error) {
	// ref: 2a4d079d0b3b
	return getJSON[InterruptedList](ctx, c, "/api/v1/recovery/interrupted")
}

// GetInterruptedWork returns the cut off work of one app with what can be done about it.
func (c *Client) GetInterruptedWork(ctx context.Context, app string) (InterruptedWork, error) {
	return getJSON[InterruptedWork](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/interrupted-work")
}

// ResolveInterruptedWork finishes or undoes one cut off move or restore.
func (c *Client) ResolveInterruptedWork(ctx context.Context, app string, req ResolveInterruptedRequest) (InterruptedRun, error) {
	var out struct {
		Run InterruptedRun `json:"run"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/interrupted-work", req, &out)
	return out.Run, err
}
