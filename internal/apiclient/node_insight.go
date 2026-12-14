package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NodeDoctor mirrors internal/api's nodeDoctorResponse.
type NodeDoctor struct {
	NodeID   string               `json:"node_id"`
	Reported bool                 `json:"reported"`
	Checks   []NodePreflightCheck `json:"checks"`
	Summary  NodePreflightSummary `json:"summary"`
}

// NodeTimelineSegment mirrors internal/nodeinsight.Segment.
type NodeTimelineSegment struct {
	State   string    `json:"state"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Seconds int64     `json:"seconds"`
}

// NodeTimeline mirrors internal/nodeinsight.Timeline.
type NodeTimeline struct {
	From          time.Time             `json:"from"`
	To            time.Time             `json:"to"`
	Segments      []NodeTimelineSegment `json:"segments"`
	Transitions   int                   `json:"transitions"`
	UptimePercent *float64              `json:"uptime_percent,omitempty"`
}

// NodeVersionSkewNode mirrors internal/nodeinsight.NodeSkew.
type NodeVersionSkewNode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	OS          string `json:"os,omitempty"`
	Arch        string `json:"arch,omitempty"`
	Online      bool   `json:"online"`
	Class       string `json:"class"`
	NeedsUpdate bool   `json:"needs_update"`
}

// NodeUpgradeStep mirrors internal/nodeinsight.PlanStep.
type NodeUpgradeStep struct {
	Order  int    `json:"order"`
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	From   string `json:"from,omitempty"`
	To     string `json:"to"`
	Note   string `json:"note,omitempty"`
}

// NodeVersionSkew mirrors internal/nodeinsight.SkewReport.
type NodeVersionSkew struct {
	ControlPlaneVersion string                `json:"control_plane_version"`
	Nodes               []NodeVersionSkewNode `json:"nodes"`
	Current             int                   `json:"current"`
	Behind              int                   `json:"behind"`
	Ahead               int                   `json:"ahead"`
	Unknown             int                   `json:"unknown"`
	Plan                []NodeUpgradeStep     `json:"plan"`
}

// GetNodeDoctor calls GET /api/v1/nodes/{id}/doctor.
func (c *Client) GetNodeDoctor(ctx context.Context, id string) (NodeDoctor, error) {
	return getJSON[NodeDoctor](ctx, c, nodePath(id)+"/doctor")
}

// GetNodeTimeline calls GET /api/v1/nodes/{id}/timeline. An empty window uses the server default.
func (c *Client) GetNodeTimeline(ctx context.Context, id, window string) (NodeTimeline, error) {
	path := nodePath(id) + "/timeline"
	if window != "" {
		path += "?window=" + url.QueryEscape(window)
	}
	return getJSON[NodeTimeline](ctx, c, path)
}

// GetNodeVersionSkew calls GET /api/v1/nodes/version-skew.
func (c *Client) GetNodeVersionSkew(ctx context.Context) (NodeVersionSkew, error) {
	return getJSON[NodeVersionSkew](ctx, c, nodesCollectionPath()+"/version-skew")
}

// NodeAgentUpdate mirrors internal/nodeinsight.UpdateDecision.
type NodeAgentUpdate struct {
	Action  string `json:"action"`
	Channel string `json:"channel"`
	Target  string `json:"target_version,omitempty"`
	Reason  string `json:"reason"`
	// AutoApply is the nodes.agent_auto_update runtime setting.
	AutoApply bool `json:"auto_apply"`
	// Waiting is why a pending update is not applying on its own.
	Waiting string `json:"waiting,omitempty"`
	Held    bool   `json:"held,omitempty"`
}

// GetNodeAgentUpdate calls GET /api/v1/nodes/{id}/agent-update.
func (c *Client) GetNodeAgentUpdate(ctx context.Context, id string) (NodeAgentUpdate, error) {
	return getJSON[NodeAgentUpdate](ctx, c, nodePath(id)+"/agent-update")
}

// NodeAgentUpdateControl calls POST or DELETE on /api/v1/nodes/{id}/agent-update/{hold|override}.
// Actions: hold, unhold, override (a one-time Update anyway request).
func (c *Client) NodeAgentUpdateControl(ctx context.Context, id, action string) error {
	method, leaf := http.MethodPost, action
	if action == "unhold" {
		method, leaf = http.MethodDelete, "hold"
	}
	return c.do(ctx, method, nodePath(id)+"/agent-update/"+leaf, nil, nil)
}

// AgentRollout mirrors internal/nodeinsight.Rollout.
type AgentRollout struct {
	WaveSize    int       `json:"wave_size"`
	Waves       int       `json:"waves,omitempty"`
	State       string    `json:"state,omitempty"`
	CurrentWave int       `json:"current_wave,omitempty"`
	OnTarget    int       `json:"on_target,omitempty"`
	Total       int       `json:"total,omitempty"`
	Halted      bool      `json:"halted"`
	Target      string    `json:"target,omitempty"`
	FailedNode  string    `json:"failed_node,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	At          time.Time `json:"at,omitempty"`
}

// GetAgentRollout calls GET /api/v1/agent-update/rollout.
func (c *Client) GetAgentRollout(ctx context.Context) (AgentRollout, error) {
	return getJSON[AgentRollout](ctx, c, "/api/v1/agent-update/rollout")
}

// AgentRolloutControl calls POST /api/v1/agent-update/rollout/{pause|resume|abort}.
func (c *Client) AgentRolloutControl(ctx context.Context, action string) (AgentRollout, error) {
	var out AgentRollout
	path, err := actionPath("rollout", action)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}
