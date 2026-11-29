package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// HubStage is one stage of a hub row: a build stage or a pipeline job.
type HubStage struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Cache      struct {
		State string `json:"state"`
	} `json:"cache"`
	Node *struct {
		ID  string `json:"id"`
		Why string `json:"why,omitempty"`
	} `json:"node,omitempty"`
}

// HubRun is one deploy or pipeline run in the shared run shape.
type HubRun struct {
	Kind       string     `json:"kind"`
	ID         string     `json:"id"`
	App        string     `json:"app"`
	Name       string     `json:"name,omitempty"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	Stages     []HubStage `json:"stages"`
}

// HubNode is a build node card.
type HubNode struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Status     string   `json:"status"`
	SlotsUsed  int      `json:"slots_used"`
	SlotsTotal int      `json:"slots_total"`
	Waiting    int      `json:"waiting"`
	Pressure   string   `json:"pressure"`
	Drivers    []string `json:"drivers,omitempty"`
	Elastic    bool     `json:"elastic,omitempty"`
	Picked     bool     `json:"picked,omitempty"`
}

// Hub is the GET /api/v1/hub response.
type Hub struct {
	Runs       []HubRun  `json:"runs"`
	Nodes      []HubNode `json:"nodes"`
	Limit      int       `json:"limit"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// HubQuery filters GET /api/v1/hub.
type HubQuery struct {
	App    string
	Status string
	Kind   string
	Cursor string
	Limit  int
}

// GetHub calls GET /api/v1/hub.
func (c *Client) GetHub(ctx context.Context, q HubQuery) (Hub, error) {
	v := url.Values{}
	for k, val := range map[string]string{"app": q.App, "status": q.Status, "kind": q.Kind, "cursor": q.Cursor} {
		if val != "" {
			v.Set(k, val)
		}
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	path := "/api/v1/hub"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	var out Hub
	return out, c.do(ctx, http.MethodGet, path, nil, &out)
}
