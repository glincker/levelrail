package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/placement"
)

// JoinCommands are ready-to-paste commands that enroll a server.
type JoinCommands struct {
	Docker string `json:"docker"`
	Podman string `json:"podman"`
	Binary string `json:"binary"`
	// MacOS is set only while the server has the macOS agent feature on.
	MacOS string `json:"macos,omitempty"`
	// CloudInit is a first-boot cloud-config, set when the token was minted with a node name.
	CloudInit string `json:"cloud_init,omitempty"`
}

// CreateNodeJoinTokenRequest optionally tailors the returned join commands.
type CreateNodeJoinTokenRequest struct {
	ControlPlaneAddr string `json:"control_plane_addr,omitempty"`
	NodeName         string `json:"node_name,omitempty"`
	Mesh             bool   `json:"mesh,omitempty"`
	Provider         string `json:"provider,omitempty"`
	Region           string `json:"region,omitempty"`
	Zone             string `json:"zone,omitempty"`
	BuildTrust       string `json:"build_trust,omitempty"`
	Builder          bool   `json:"builder,omitempty"`
}

// CreateNodeJoinTokenFor calls POST /api/v1/nodes/join-tokens with req.
func (c *Client) CreateNodeJoinTokenFor(ctx context.Context, req CreateNodeJoinTokenRequest) (CreateNodeJoinTokenResponse, error) {
	var out CreateNodeJoinTokenResponse
	err := c.do(ctx, http.MethodPost, nodesCollectionPath()+"/join-tokens", req, &out)
	return out, err
}

// NodeMoveStep is one recorded phase of a node move.
type NodeMoveStep struct {
	Phase   string `json:"phase"`
	Outcome string `json:"outcome"`
	Message string `json:"message,omitempty"`
	At      string `json:"at"`
}

// NodeMoveResource mirrors internal/api's nodeMoveResource.
type NodeMoveResource struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Resource   string         `json:"resource"`
	FromNodeID string         `json:"from_node_id"`
	ToNodeID   string         `json:"to_node_id"`
	Stateful   bool           `json:"stateful"`
	Volumes    []string       `json:"volumes"`
	Phase      string         `json:"phase"`
	Status     string         `json:"status"`
	Error      string         `json:"error,omitempty"`
	DrainID    string         `json:"drain_id,omitempty"`
	Steps      []NodeMoveStep `json:"steps"`
	StartedAt  string         `json:"started_at"`
	UpdatedAt  string         `json:"updated_at"`
	FinishedAt string         `json:"finished_at,omitempty"`
	Method     string         `json:"method,omitempty"`
	// CancelRequested stays true once someone asked to cancel the move.
	CancelRequested bool `json:"cancel_requested,omitempty"`
	// SafetyCopy is a volume still on the target node with the data that was there before the move.
	SafetyCopy string `json:"safety_copy,omitempty"`
	// Progress is present only while volume data is being copied.
	Progress *NodeMoveProgress `json:"progress,omitempty"`
}

// NodeMoveProgress is how far a volume copy has got. Unknown totals are omitted.
type NodeMoveProgress struct {
	BytesCopied int64 `json:"bytes_copied"`
	TotalBytes  int64 `json:"total_bytes,omitempty"`
	SecondsLeft int64 `json:"seconds_left,omitempty"`
}

// statusRunning is the in-flight status of a node move or drain.
const statusRunning = "running"

// Done reports whether the move reached a final status.
func (m NodeMoveResource) Done() bool { return m.Status != statusRunning }

// DrainBlocked is a resource a drain could not move.
type DrainBlocked struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// NodeDrainResource mirrors internal/api's nodeDrainResource.
type NodeDrainResource struct {
	ID           string             `json:"id"`
	NodeID       string             `json:"node_id"`
	TargetNodeID string             `json:"target_node_id,omitempty"`
	Status       string             `json:"status"`
	Error        string             `json:"error,omitempty"`
	Blocked      []DrainBlocked     `json:"blocked"`
	Moves        []NodeMoveResource `json:"moves"`
	StartedAt    string             `json:"started_at"`
	UpdatedAt    string             `json:"updated_at"`
	FinishedAt   string             `json:"finished_at,omitempty"`
}

// Done reports whether the drain reached a final status.
func (d NodeDrainResource) Done() bool { return d.Status != statusRunning }

// StartMove calls POST /api/v1/{apps|databases}/{name}/move. kind is "app" or
// "database"; an empty nodeID lets the scheduler pick.
func (c *Client) StartMove(ctx context.Context, kind, name, nodeID string) (NodeMoveResource, error) {
	var out NodeMoveResource
	err := c.do(ctx, http.MethodPost, movePath(kind, name)+"/move", map[string]string{"node_id": nodeID}, &out)
	return out, err
}

// MovePreview mirrors internal/api's movePreviewResource.
type MovePreview struct {
	Kind          string   `json:"kind"`
	Resource      string   `json:"resource"`
	FromNodeID    string   `json:"from_node_id"`
	ToNodeID      string   `json:"to_node_id"`
	Stateful      bool     `json:"stateful"`
	Volumes       []string `json:"volumes"`
	Method        string   `json:"method,omitempty"`
	ImageTransfer string   `json:"image_transfer,omitempty"`
	Downtime      bool     `json:"downtime"`
	DataSizeBytes *int64   `json:"data_size_bytes,omitempty"`
	Allowed       bool     `json:"allowed"`
	Refusal       string   `json:"refusal,omitempty"`
	Retryable     bool     `json:"retryable,omitempty"`
	Remedy        string   `json:"remedy,omitempty"`
}

// PreviewMove calls GET /api/v1/{apps|databases}/{name}/move/preview, which changes nothing.
func (c *Client) PreviewMove(ctx context.Context, kind, name, nodeID string) (MovePreview, error) {
	path := movePath(kind, name) + "/move/preview"
	if nodeID != "" {
		path += "?" + url.Values{"node_id": {nodeID}}.Encode()
	}
	return getJSON[MovePreview](ctx, c, path)
}

func movePath(kind, name string) string {
	if kind == "database" {
		return "/api/v1/databases/" + PathEscape(name)
	}
	return "/api/v1/apps/" + PathEscape(name)
}

// GetNodeMove calls GET /api/v1/node-moves/{id}.
func (c *Client) GetNodeMove(ctx context.Context, id string) (NodeMoveResource, error) {
	return getJSON[NodeMoveResource](ctx, c, "/api/v1/node-moves/"+PathEscape(id))
}

// ListNodeMoves calls GET /api/v1/node-moves with optional filters.
func (c *Client) ListNodeMoves(ctx context.Context, kind, resource, status string) ([]NodeMoveResource, error) {
	q := url.Values{}
	for k, v := range map[string]string{"kind": kind, "resource": resource, "status": status} {
		if v != "" {
			q.Set(k, v)
		}
	}
	path := "/api/v1/node-moves"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[[]NodeMoveResource](ctx, c, path)
}

// StartNodeDrain calls POST /api/v1/nodes/{id}/drain and returns the drain job.
func (c *Client) StartNodeDrain(ctx context.Context, id, targetNodeID string) (NodeDrainResource, error) {
	path := nodePath(id) + "/drain"
	if targetNodeID != "" {
		path += "?" + url.Values{"target_node_id": {targetNodeID}}.Encode()
	}
	var out NodeDrainResource
	err := c.do(ctx, http.MethodPost, path, nil, &out)
	return out, err
}

// NodeDrainPlanItem is one app, database, read copy or model on a node and where a drain would send it.
type NodeDrainPlanItem struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	TargetNode *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"target_node"`
	Reason string `json:"reason,omitempty"`
	Method string `json:"method,omitempty"`
}

// NodeDrainPlan is the read only preview of a drain: nothing changed.
type NodeDrainPlan struct {
	NodeID string              `json:"node_id"`
	Items  []NodeDrainPlanItem `json:"items"`
	Moves  int                 `json:"moves"`
	Stays  int                 `json:"stays"`
	// Retire is set only by GetNodeRetirePlan, and stays nil on a server too old to check.
	Retire *NodeRetireCheck `json:"retire,omitempty"`
}

// GetNodeDrainPlan calls GET /api/v1/nodes/{id}/drain-plan.
func (c *Client) GetNodeDrainPlan(ctx context.Context, id, targetNodeID string) (NodeDrainPlan, error) {
	path := nodePath(id) + "/drain-plan"
	if targetNodeID != "" {
		path += "?" + url.Values{"target_node_id": {targetNodeID}}.Encode()
	}
	return getJSON[NodeDrainPlan](ctx, c, path)
}

// NodePlacedResource is one app or database placed on a node.
type NodePlacedResource struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Detail      string `json:"detail"`
	Status      string `json:"status"`
	Replicas    int    `json:"replicas,omitempty"`
	MemoryBytes int64  `json:"memory_bytes,omitempty"`
	NanoCPUs    int64  `json:"nano_cpus,omitempty"`
}

// NodeResources is everything the caller may read that is placed on a node.
type NodeResources struct {
	NodeID    string               `json:"node_id"`
	Resources []NodePlacedResource `json:"resources"`
}

// ListNodeResources calls GET /api/v1/nodes/{id}/resources.
func (c *Client) ListNodeResources(ctx context.Context, id string) (NodeResources, error) {
	return getJSON[NodeResources](ctx, c, nodePath(id)+"/resources")
}

// GetNodeDrain calls GET /api/v1/node-drains/{id}.
func (c *Client) GetNodeDrain(ctx context.Context, id string) (NodeDrainResource, error) {
	return getJSON[NodeDrainResource](ctx, c, "/api/v1/node-drains/"+PathEscape(id))
}

// ListNodeDrains calls GET /api/v1/nodes/{id}/drains.
func (c *Client) ListNodeDrains(ctx context.Context, nodeID string) ([]NodeDrainResource, error) {
	return getJSON[[]NodeDrainResource](ctx, c, nodePath(nodeID)+"/drains")
}

// NodeLabels is the body of the node labels routes.
type NodeLabels struct {
	Labels map[string]string `json:"labels"`
}

// GetNodeLabels calls GET /api/v1/nodes/{id}/labels.
func (c *Client) GetNodeLabels(ctx context.Context, id string) (NodeLabels, error) {
	return getJSON[NodeLabels](ctx, c, nodePath(id)+"/labels")
}

// SetNodeLabels calls PUT /api/v1/nodes/{id}/labels, replacing the set.
func (c *Client) SetNodeLabels(ctx context.Context, id string, labels map[string]string) (NodeLabels, error) {
	var out NodeLabels
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/labels", NodeLabels{Labels: labels}, &out)
	return out, err
}

// NodeTaint is one taint on a node; Effect is NoSchedule, PreferNoSchedule or NoExecute.
type NodeTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

// NodeTaints is the body of the node taints routes.
type NodeTaints struct {
	Taints []NodeTaint `json:"taints"`
}

// GetNodeTaints calls GET /api/v1/nodes/{id}/taints.
func (c *Client) GetNodeTaints(ctx context.Context, id string) (NodeTaints, error) {
	return getJSON[NodeTaints](ctx, c, nodePath(id)+"/taints")
}

// SetNodeTaints calls PUT /api/v1/nodes/{id}/taints, replacing the set.
func (c *Client) SetNodeTaints(ctx context.Context, id string, taints []NodeTaint) (NodeTaints, error) {
	if taints == nil {
		taints = []NodeTaint{}
	}
	var out NodeTaints
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/taints", NodeTaints{Taints: taints}, &out)
	return out, err
}

// PlacementRejection says why a node is not eligible.
type PlacementRejection struct {
	NodeID string `json:"node_id"`
	Reason string `json:"reason"`
}

// PlacementResource mirrors internal/api's placementResource.
type PlacementResource struct {
	Kind         string                 `json:"kind"`
	Name         string                 `json:"name"`
	NodeID       string                 `json:"node_id"`
	NodeSelector map[string]string      `json:"node_selector"`
	Tolerations  []placement.Toleration `json:"tolerations"`
	Affinity     *placement.Affinity    `json:"affinity,omitempty"`
	Eligible     []string               `json:"eligible_node_ids"`
	Rejected     []PlacementRejection   `json:"rejected"`
	Warnings     []string               `json:"warnings,omitempty"`
}

// GetPlacement calls GET /api/v1/{apps|databases}/{name}/placement.
func (c *Client) GetPlacement(ctx context.Context, kind, name string) (PlacementResource, error) {
	return getJSON[PlacementResource](ctx, c, movePath(kind, name)+"/placement")
}

// SetPlacement calls PUT /api/v1/{apps|databases}/{name}/placement.
func (c *Client) SetPlacement(ctx context.Context, kind, name string, selector map[string]string) (PlacementResource, error) {
	var out PlacementResource
	err := c.do(ctx, http.MethodPut, movePath(kind, name)+"/placement", map[string]map[string]string{"node_selector": selector}, &out)
	return out, err
}

// SetPlacementRules calls PUT .../placement with tolerations and affinity. A nil
// selector, tolerations or affinity is left unchanged on the server.
func (c *Client) SetPlacementRules(ctx context.Context, kind, name string, selector map[string]string, tols *[]placement.Toleration, aff *placement.Affinity) (PlacementResource, error) {
	body := map[string]any{}
	if selector != nil {
		body["node_selector"] = selector
	}
	if tols != nil {
		body["tolerations"] = *tols
	}
	if aff != nil {
		body["affinity"] = aff
	}
	var out PlacementResource
	err := c.do(ctx, http.MethodPut, movePath(kind, name)+"/placement", body, &out)
	return out, err
}

// MeshLink is one direction of a node pair.
type MeshLink struct {
	State         string     `json:"state"`
	LastHandshake *time.Time `json:"last_handshake,omitempty"`
	Endpoint      string     `json:"endpoint,omitempty"`
}

// MeshPair is one node pair's connectivity.
type MeshPair struct {
	A      string   `json:"a"`
	B      string   `json:"b"`
	Status string   `json:"status"`
	AToB   MeshLink `json:"a_to_b"`
	BToA   MeshLink `json:"b_to_a"`
	Hint   string   `json:"hint,omitempty"`
}

// MeshConnectivityNode is one mesh member and whether its view was readable.
type MeshConnectivityNode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MeshAddress string `json:"mesh_address"`
	ViewError   string `json:"view_error,omitempty"`
	// ControlRTTMS is the control plane to server round trip, nil when unknown.
	ControlRTTMS *float64 `json:"control_rtt_ms,omitempty"`
}

// MeshConnectivity mirrors GET /api/v1/mesh/connectivity.
type MeshConnectivity struct {
	Nodes     []MeshConnectivityNode `json:"nodes"`
	Pairs     []MeshPair             `json:"pairs"`
	CheckedAt time.Time              `json:"checked_at"`
}

// GetMeshConnectivity calls GET /api/v1/mesh/connectivity.
func (c *Client) GetMeshConnectivity(ctx context.Context) (MeshConnectivity, error) {
	return getJSON[MeshConnectivity](ctx, c, "/api/v1/mesh/connectivity")
}
