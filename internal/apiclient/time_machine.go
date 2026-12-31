package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/iac"
)

const timeMachinePath = "/api/v1/time-machine"

// TimeMachineCause is who caused a point and through which request.
type TimeMachineCause struct {
	Actor  string `json:"actor"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Count  int    `json:"count"`
}

// TimeMachineRef names one resource document.
type TimeMachineRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// TimeMachineChange is one resource a point differs in from the one before it.
type TimeMachineChange struct {
	Op   string `json:"op"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// TimeMachineChanges counts every difference; Items may be cut short.
type TimeMachineChanges struct {
	Added   int                 `json:"added"`
	Changed int                 `json:"changed"`
	Removed int                 `json:"removed"`
	Items   []TimeMachineChange `json:"items"`
}

// TimeMachinePoint is one recorded state of the server.
type TimeMachinePoint struct {
	ID       int64              `json:"id"`
	At       time.Time          `json:"at"`
	Label    string             `json:"label"`
	Pinned   bool               `json:"pinned"`
	Causes   []TimeMachineCause `json:"causes"`
	Counts   map[string]int     `json:"counts"`
	Changes  TimeMachineChanges `json:"changes"`
	Warnings []string           `json:"warnings"`
}

// TimeMachineList is GET /api/v1/time-machine.
type TimeMachineList struct {
	Enabled    bool               `json:"enabled"`
	KeepDays   int                `json:"keep_days"`
	Items      []TimeMachinePoint `json:"items"`
	NextBefore int64              `json:"next_before"`
}

// TimeMachineFile is one stored resource document.
type TimeMachineFile struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// TimeMachineDetail is a point with its documents.
type TimeMachineDetail struct {
	TimeMachinePoint
	Files []TimeMachineFile `json:"files"`
}

// TimeMachineDiffItem is one resource that differs between two points.
type TimeMachineDiffItem struct {
	Op     string            `json:"op"`
	Kind   string            `json:"kind"`
	Name   string            `json:"name"`
	Fields []iac.FieldChange `json:"fields"`
}

// TimeMachineDiff is GET /api/v1/time-machine/{id}/diff.
type TimeMachineDiff struct {
	From     json.RawMessage       `json:"from"`
	To       json.RawMessage       `json:"to"`
	Items    []TimeMachineDiffItem `json:"items"`
	Warnings []string              `json:"warnings"`
}

// TimeMachineNote explains something a restore cannot bring back.
type TimeMachineNote struct {
	Code   string `json:"code"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// TimeMachinePlan is what restoring a point would do.
type TimeMachinePlan struct {
	Plan         iac.Plan          `json:"plan"`
	Notes        []TimeMachineNote `json:"notes"`
	CreatedSince []TimeMachineRef  `json:"created_since"`
}

// TimeMachineRestore is the outcome of a restore.
type TimeMachineRestore struct {
	iac.ApplyResult
	BeforeSnapshotID int64 `json:"before_snapshot_id"`
	// Undone were deleted and are back through the undo window.
	Undone []TimeMachineRef `json:"undone"`
}

type timeMachineRestoreRequest struct {
	Resources        []TimeMachineRef `json:"resources,omitempty"`
	ExpectedPlanHash string           `json:"expected_plan_hash,omitempty"`
}

func timeMachinePoint(id int64) string {
	// ref: 0c389095e0a2
	return timeMachinePath + "/" + strconv.FormatInt(id, 10)
}

// TimeMachine lists points, newest first; before is an id to page from.
func (c *Client) TimeMachine(ctx context.Context, limit int, before int64) (TimeMachineList, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if before > 0 {
		q.Set("before", strconv.FormatInt(before, 10))
	}
	return getJSON[TimeMachineList](ctx, c, timeMachinePath+"?"+q.Encode())
}

// TimeMachineAt returns the point in force at that moment.
func (c *Client) TimeMachineAt(ctx context.Context, at time.Time) (TimeMachinePoint, error) {
	q := url.Values{"at": {at.UTC().Format(time.RFC3339)}}
	// The reply is read both as a list and as a bare point.
	out, err := getJSON[struct {
		Items []TimeMachinePoint `json:"items"`
		TimeMachinePoint
	}](ctx, c, timeMachinePath+"?"+q.Encode())
	if err != nil {
		return TimeMachinePoint{}, err
	}
	if len(out.Items) > 0 {
		return out.Items[0], nil
	}
	if out.ID == 0 {
		return TimeMachinePoint{}, errors.New("no point was recorded that early")
	}
	return out.TimeMachinePoint, nil
}

// TimeMachineShow returns one point with its documents.
func (c *Client) TimeMachineShow(ctx context.Context, id int64) (TimeMachineDetail, error) {
	return getJSON[TimeMachineDetail](ctx, c, timeMachinePoint(id))
}

// TimeMachineCompare diffs a point against another id, or "now" when to is empty.
func (c *Client) TimeMachineCompare(ctx context.Context, id int64, to string) (TimeMachineDiff, error) {
	if to == "" {
		to = "now"
	}
	q := url.Values{"to": {to}}
	return getJSON[TimeMachineDiff](ctx, c, timeMachinePoint(id)+"/diff?"+q.Encode())
}

// SaveTimeMachinePoint records a pinned point now.
func (c *Client) SaveTimeMachinePoint(ctx context.Context, label string) (TimeMachinePoint, error) {
	var out TimeMachinePoint
	err := c.do(ctx, http.MethodPost, timeMachinePath, map[string]string{"label": label}, &out)
	return out, err
}

// UpdateTimeMachinePoint changes the label or the pin; nil leaves a field alone.
func (c *Client) UpdateTimeMachinePoint(ctx context.Context, id int64, label *string, pinned *bool) (TimeMachinePoint, error) {
	body := struct {
		Label  *string `json:"label,omitempty"`
		Pinned *bool   `json:"pinned,omitempty"`
	}{label, pinned}
	var out TimeMachinePoint
	err := c.do(ctx, http.MethodPatch, timeMachinePoint(id), body, &out)
	return out, err
}

// PlanTimeMachineRestore plans a restore; no resources means all of them.
func (c *Client) PlanTimeMachineRestore(ctx context.Context, id int64, resources []TimeMachineRef) (TimeMachinePlan, error) {
	var out TimeMachinePlan
	err := c.do(ctx, http.MethodPost, timeMachinePoint(id)+"/plan", timeMachineRestoreRequest{Resources: resources}, &out)
	return out, err
}

// RestoreTimeMachine applies the plan whose hash was shown.
func (c *Client) RestoreTimeMachine(ctx context.Context, id int64, resources []TimeMachineRef, planHash string) (TimeMachineRestore, error) {
	var out struct {
		Result *iac.ApplyResult `json:"result"`
		TimeMachineRestore
	}
	req := timeMachineRestoreRequest{Resources: resources, ExpectedPlanHash: planHash}
	if err := c.do(ctx, http.MethodPost, timeMachinePoint(id)+"/restore", req, &out); err != nil {
		return TimeMachineRestore{}, asIssues(err)
	}
	// The apply endpoint nests its result; accept either shape.
	if out.Result != nil {
		out.ApplyResult = *out.Result
	}
	return out.TimeMachineRestore, nil
}
