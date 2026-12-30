package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// nodeJoinTokenTTL is the default join token lifetime; APP_NODE_JOIN_TOKEN_TTL overrides it.
const nodeJoinTokenTTL = 15 * time.Minute

// NodeStore is the store surface the node-management handlers need.
// *store.DB satisfies this structurally, the same narrow
// consumer-defined interface convention every other Store sub-interface
// in this package already follows.
type NodeStore interface {
	ListNodes(ctx context.Context) ([]store.Node, error)
	GetNode(ctx context.Context, id string) (*store.Node, error)
	DeleteNode(ctx context.Context, id string) error
	SaveNodeJoinToken(ctx context.Context, t store.NodeJoinToken) error
	UpdateNodeWorkloads(ctx context.Context, id string, acceptsApp, acceptsBuild bool) error
	// UpdateNodeRegion sets a node's optional location label, backing
	// PUT /api/v1/nodes/{id}/region.
	UpdateNodeRegion(ctx context.Context, id, region string) error
	// UpdateNodeFailureDomain replaces provider, region and zone together.
	UpdateNodeFailureDomain(ctx context.Context, id, provider, region, zone string) error
	// SetNodeSchedulable is the cordon/uncordon mutation.
	SetNodeSchedulable(ctx context.Context, id string, schedulable bool) error
	RevokeNodeCert(ctx context.Context, id string, now time.Time) error
}

// nodeResource is the wire shape for a node.
type nodeResource struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Address         string     `json:"address,omitempty"`
	Status          string     `json:"status"`
	CertFingerprint string     `json:"cert_fingerprint,omitempty"`
	JoinedAt        *time.Time `json:"joined_at,omitempty"`
	LastSeenAt      *time.Time `json:"last_seen_at,omitempty"`
	// OfflineSince is the last heartbeat of a node that is offline now, the
	// moment it stopped being reachable. Omitted while the node is not offline.
	OfflineSince *time.Time `json:"offline_since,omitempty"`
	// Schedulable is the cordon state: false means the node
	// refuses new placements (handleSetAppNode, handleDrainNode) while
	// whatever's already running there keeps running, see
	// store.Node.Schedulable's own doc comment for why this is a
	// separate field from Status rather than folded into it.
	Schedulable           bool `json:"schedulable"`
	AcceptsAppWorkloads   bool `json:"accepts_app_workloads"`
	AcceptsBuildWorkloads bool `json:"accepts_build_workloads"`
	// Region is the node's optional, free-text location label (migration
	// 0252), display/grouping metadata only. "" (omitted on the wire)
	// means unset.
	Region    string    `json:"region,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Zone      string    `json:"zone,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// BuildTrust is the builder tier (server, managed or personal), set on list and get.
	BuildTrust string `json:"build_trust,omitempty"`
	// AlertStatus is only populated by handleGetNode (a single-node
	// fetch), never handleListNodes: it costs a handful of live metrics
	// queries per kind, which is fine for one node on its own detail page
	// but would multiply into a real N+1 if run for every row in the node
	// list. nil when telemetry isn't configured on this control plane.
	AlertStatus *nodeAlertStatusResource `json:"alert_status,omitempty"`
	// IsLocal is true for the one node running the control plane process
	// itself: the only node HostDiskCollector/HostMemoryCollector's
	// disk/memory readings are real for (see nodeHostMetrics in
	// node_metrics.go), stamped by the caller since toNodeResource is a
	// plain store.Node -> wire mapper with no Router access.
	IsLocal bool `json:"is_local"`
	// ResourceCount is apps plus databases placed on this node, list only.
	ResourceCount int `json:"resource_count,omitempty"`
	// StatusReason is a machine-readable code explaining a status that
	// needs operator action (nodeReason*), empty when nothing is wrong.
	StatusReason string `json:"status_reason,omitempty"`
	// GPU is set when the node has reported an NVIDIA GPU.
	GPU *nodeGPUResource `json:"gpu,omitempty"`
	// Cert and Agent are the agent certificate lifecycle and the agent's
	// self-reported build (node_cert.go, ADR 021).
	Cert  *nodeCertResource  `json:"cert,omitempty"`
	Agent *nodeAgentResource `json:"agent,omitempty"`
	// Failure is set while the node has a live failure state (node_failure.go).
	Failure *nodeFailureSummary `json:"failure,omitempty"`
	// PlacedApps, PlacedDatabases and Labels are single-node fetch only.
	PlacedApps      []string          `json:"placed_apps,omitempty"`
	PlacedDatabases []string          `json:"placed_databases,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Taints          []placement.Taint `json:"taints,omitempty"`
	// SSHHostKey is set only while a changed ssh host key waits for an explicit accept.
	SSHHostKey *nodeSSHHostKeyResource `json:"ssh_host_key,omitempty"`
	// ProviderState and ProviderWarning come from the provider machine link; the warning is a code (missing, destroying, destroyed, suspended).
	ProviderState        string     `json:"provider_state,omitempty"`
	ProviderWarning      string     `json:"provider_warning,omitempty"`
	ProviderMissingSince *time.Time `json:"provider_missing_since,omitempty"`
	// Lifecycle is the one word state of the server, set on list, get, cordon and uncordon.
	Lifecycle *serverLifecycle `json:"lifecycle,omitempty"`
}

// nodeAlertStatusResource is alerting.NodeAlertStatus's wire shape: each
// field is "ok", "firing", or "unknown" (alerting.NodeAlertState).
type nodeAlertStatusResource struct {
	PatchStatus       string `json:"patch_status"`
	NodeDiskSpace     string `json:"node_disk_space"`
	NodeResourceUsage string `json:"node_resource_usage"`
}

func toNodeAlertStatusResource(s alerting.NodeAlertStatus) nodeAlertStatusResource {
	return nodeAlertStatusResource{
		PatchStatus:       string(s.PatchStatus),
		NodeDiskSpace:     string(s.NodeDiskSpace),
		NodeResourceUsage: string(s.NodeResourceUsage),
	}
}

// nodeReasonEnrolledNeverConnected marks a node whose join token was spent
// but whose agent never opened a session (identity could not be saved, or
// the agent died); the next action is to delete the node and re-enrol.
const nodeReasonEnrolledNeverConnected = "enrolled_never_connected"

const defaultNodePendingStaleAfter = 5 * time.Minute

// nodePendingStaleAfter reads APP_NODE_PENDING_STALE_AFTER, how long an
// enrolled node may stay pending before it is flagged as stuck.
func nodePendingStaleAfter() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("APP_NODE_PENDING_STALE_AFTER")); err == nil && d > 0 {
		return d
	}
	return defaultNodePendingStaleAfter
}

// nodeStatusReason returns the status reason code for n, or "".
func nodeStatusReason(n store.Node, now time.Time, staleAfter time.Duration) string {
	if n.Status == store.NodeStatusPending && n.LastSeenAt == nil && now.Sub(n.CreatedAt) > staleAfter {
		return nodeReasonEnrolledNeverConnected
	}
	return ""
}

func toNodeResource(n store.Node) nodeResource {
	// Enrollment never stamps address or joined time, so show the mesh address
	// and the row's creation time (the enrollment moment) rather than blanks.
	address := n.Address
	if address == "" {
		address = n.MeshAddress
	}
	joined := n.JoinedAt
	if joined == nil && n.Status != store.NodeStatusPending && !n.CreatedAt.IsZero() {
		c := n.CreatedAt
		joined = &c
	}
	var offlineSince *time.Time
	if n.Status == store.NodeStatusOffline {
		offlineSince = n.LastSeenAt
	}
	return nodeResource{
		ID:                    n.ID,
		Name:                  n.Name,
		Address:               address,
		Status:                string(n.Status),
		CertFingerprint:       n.CertFingerprint,
		JoinedAt:              joined,
		LastSeenAt:            n.LastSeenAt,
		OfflineSince:          offlineSince,
		Schedulable:           n.Schedulable,
		AcceptsAppWorkloads:   n.AcceptsAppWorkloads,
		AcceptsBuildWorkloads: n.AcceptsBuildWorkloads,
		Region:                n.Region,
		Provider:              n.Provider,
		Zone:                  n.Zone,
		CreatedAt:             n.CreatedAt,
	}
}

// errNodeCordoned is validatePlacementTarget's sentinel for "this node
// exists but isn't accepting new placements right now." Distinct from
// store.ErrNodeNotFound so callers (handleSetAppNode, handleDrainNode)
// can each pick their own wording, both still a 400: neither is a server
// failure.
var errNodeCordoned = errors.New("api: node is cordoned")

// errNodeClusterAgent wraps errNodeCordoned so older callers that only know cordon still refuse it.
var errNodeClusterAgent = fmt.Errorf("%w: node only serves a kubernetes cluster", errNodeCordoned)

// validatePlacementTarget checks nodeID is safe to place or move a
// resource onto: a real, schedulable node, or the empty string (the
// local-node sentinel, DesiredService.NodeID's own doc comment), which
// has no row in the nodes table to check and is always valid. Shared by
// handleSetAppNode and handleDrainNode (validating the drain
// target) so the "is this a legal placement target"
// rule lives in exactly one place. Returns store.ErrNodeNotFound or
// errNodeCordoned, both handled explicitly by callers rather than this
// helper writing the HTTP response itself, since the two call sites want
// different wording for the same failure.
func (rt *Router) validatePlacementTarget(ctx context.Context, nodeID string) error {
	if nodeID == "" {
		return nil
	}
	node, err := rt.nodes.GetNode(ctx, nodeID)
	if err != nil {
		return err
	}
	if node.Role == store.NodeRoleClusterAgent {
		return errNodeClusterAgent
	}
	if !node.Schedulable {
		return errNodeCordoned
	}
	return nil
}

// respondPlacementValidationError translates a validatePlacementTarget
// error into the right HTTP response: 400 for a known-bad node_id
// (unknown or cordoned), or 500 (logged under logMessage) for anything
// else. Shared by handleCreateApp/handleCreateDatabase's explicit-node_id
// branch and handleSetAppNode's node-move validation, all three of which
// want the identical "unknown node_id" / "node is cordoned..." wording;
// handleDrainNode keeps its own inline switch since it wants different
// wording ("target_node_id") for the same failure, the reason
// validatePlacementTarget's own doc comment gives for not writing the
// response itself.
func (rt *Router) respondPlacementValidationError(w http.ResponseWriter, err error, nodeID, logMessage string) {
	switch {
	case errors.Is(err, errNodeClusterAgent):
		writeCodedError(w, http.StatusBadRequest, errCodeNodeClusterAgent, "node only serves a kubernetes cluster and takes no apps, databases, builds or volumes")
	case errors.Is(err, store.ErrNodeNotFound):
		writeError(w, http.StatusBadRequest, "unknown node_id")
	case errors.Is(err, errNodeCordoned):
		writeError(w, http.StatusBadRequest, "node is cordoned and not accepting new placements")
	default:
		rt.internalError(w, logMessage, err, slog.String("node_id", nodeID))
	}
}

// handleListNodes handles GET /api/v1/nodes with optional q, limit and
// offset (same shape as handleListApps). Without limit the full list
// returns as before; X-Total-Count always carries the match count
// before paging. Falls back to the plain, unfiltered ListNodes when
// rt.nodes doesn't implement nodeFilterStore (only a test fake would
// not; *store.DB always does).
func (rt *Router) handleListNodes(w http.ResponseWriter, r *http.Request) {
	var nodes []store.Node
	var total int
	if fs, ok := rt.nodes.(nodeFilterStore); ok {
		var err error
		nodes, total, err = fs.ListNodesFiltered(r.Context(), parseNodeListFilter(r))
		if err != nil {
			rt.internalError(w, "api: list nodes failed", err)
			return
		}
	} else {
		all, err := rt.nodes.ListNodes(r.Context())
		if err != nil {
			rt.internalError(w, "api: list nodes failed", err)
			return
		}
		nodes, total = all, len(all)
	}
	if sel, err := parseV2Selector(r.URL.Query().Get(labelQueryParam)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	} else if len(sel) > 0 {
		if nodes, err = rt.filterNodesByLabels(r.Context(), nodes, sel); err != nil {
			rt.internalError(w, "api: list nodes failed", err)
			return
		}
		total = len(nodes)
	}
	gpus := rt.nodeGPUResources(r.Context())
	renewal := rt.renewalStates(r.Context())
	now := time.Now()
	var counts map[string]int
	if cs, ok := rt.nodes.(nodeResourceCountStore); ok {
		counts, _ = cs.NodeResourceCounts(r.Context())
	}
	failures := rt.failureSummaries(r.Context())
	tiers := rt.nodeBuildTrusts(r.Context())
	var pendingKeys map[string]store.SSHHostKeyState
	if hs, ok := rt.sshHostKeys(); ok && rt.callerIsRoot(r) {
		pendingKeys, _ = hs.ListSSHHostKeyPending(r.Context())
	}
	providerLinks := rt.providerLinksByNode(r.Context())
	deletes := rt.serverDeletes(r.Context(), nodes)
	out := make([]nodeResource, 0, len(nodes))
	for _, n := range nodes {
		res := toNodeResource(n)
		applyProviderLink(&res, providerLinks)
		res.BuildTrust = tiers[n.ID]
		res.Failure = failures[n.ID]
		res.IsLocal = n.ID == rt.localNodeID
		res.ResourceCount = counts[n.ID]
		if res.IsLocal {
			res.ResourceCount += counts[""]
		}
		res.Lifecycle = rt.nodeLifecycle(r.Context(), n, res.ResourceCount, deletes)
		res.StatusReason = nodeStatusReason(n, now, nodePendingStaleAfter())
		res.GPU = gpus[n.ID]
		res.Cert, res.Agent = rt.nodeCertAndAgent(n, now, renewal)
		if st, ok := pendingKeys[n.ID]; ok {
			hk := toNodeSSHHostKeyResource(n.ID, st)
			res.SSHHostKey = &hk
		}
		out = append(out, res)
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	writeJSON(w, http.StatusOK, out)
}

// handleGetNode returns one node's details, capacity and health.
//
// handleGetNode handles GET /api/v1/nodes/{id}. When telemetry is
// configured, the response also carries alert_status: a live re-evaluation
// of this node's patch_status/node_disk_space/node_resource_usage
// standing via alerting.CheckNodeAlertStatus, not a rule's stored
// aggregate LastValue (which only ever names the worst node across the
// whole fleet, never which one).
func (rt *Router) handleGetNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		// The CLI and operators know nodes by name, so accept it here too.
		n, err = rt.nodeByName(r.Context(), id)
	}
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get node failed", err, slog.String("node_id", id))
		return
	}

	res := toNodeResource(*n)
	applyProviderLink(&res, rt.providerLinksByNode(r.Context()))
	res.BuildTrust = rt.nodeBuildTrusts(r.Context())[n.ID]
	rt.fillNodeWorkloads(r.Context(), &res)
	res.Lifecycle = rt.oneNodeLifecycle(r.Context(), *n)
	res.IsLocal = n.ID == rt.localNodeID
	res.StatusReason = nodeStatusReason(*n, time.Now(), nodePendingStaleAfter())
	res.GPU = rt.nodeGPUResources(r.Context())[n.ID]
	res.Failure = rt.failureSummaries(r.Context())[n.ID]
	res.Cert, res.Agent = rt.nodeCertAndAgent(*n, time.Now(), rt.renewalStates(r.Context()))
	if hs, ok := rt.sshHostKeys(); ok && rt.callerIsRoot(r) {
		if st, err := hs.GetSSHHostKeyStateByNode(r.Context(), n.ID); err == nil && st.PendingFingerprint != "" {
			hk := toNodeSSHHostKeyResource(n.ID, st)
			res.SSHHostKey = &hk
		}
	}
	if res.IsLocal && res.Agent != nil {
		if kind := rt.detectRuntimeInfo(r.Context()).Kind; kind != docker.RuntimeKindUnknown {
			res.Agent.RuntimeKind = string(kind)
		}
	}
	if rt.telemetry != nil {
		th := rt.nodeAlertThresholds
		status := alerting.CheckNodeAlertStatus(r.Context(), *n, rt.apps, rt.telemetry,
			th.patchStatus, th.nodeDiskSpace, th.nodeCPU, th.nodeMemory, time.Now(), rt.logger)
		wire := toNodeAlertStatusResource(status)
		res.AlertStatus = &wire
	}
	writeJSON(w, http.StatusOK, res)
}

// handleDeleteNode removes a node from the cluster.
//
// handleDeleteNode handles DELETE /api/v1/nodes/{id}. Idempotent at the
// store layer (store.DeleteNode), matching handleDeleteAlertRule's own
// idempotent-delete shape: deleting an already-gone or never-placed-on
// node ID proceeds straight through, both list calls below simply
// return empty.
//
// The drain check is what makes this a real, safe delete instead of only
// ever failing loudly: it refuses to run (409) while any service or
// database still has this node as its NodeID, pointing the operator at
// POST .../drain, the only way those placements actually clear (short
// of manually moving each one via PUT /api/v1/apps/{name}/node). Once
// drained, the same request that was refused now succeeds with no other
// change needed.
func (rt *Router) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	services, err := rt.apps.ListDesiredServicesByNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete node: list placed services failed", err, slog.String("node_id", id))
		return
	}
	databases, err := rt.databases.ListDesiredDatabasesByNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete node: list placed databases failed", err, slog.String("node_id", id))
		return
	}
	if len(services) > 0 || len(databases) > 0 {
		apps, dbs := make([]string, len(services)), make([]string, len(databases))
		for i, s := range services {
			apps[i] = s.Name
		}
		for i, d := range databases {
			dbs[i] = d.Name
		}
		writeError(w, http.StatusConflict, fmt.Sprintf(
			"node %q still has %d service(s)%s and %d database(s)%s placed on it; drain it first",
			id, len(apps), namedSample(apps), len(dbs), namedSample(dbs),
		))
		return
	}

	del := rt.nodes.DeleteNode
	if f, ok := rt.nodes.(interface {
		DeleteNodeForce(ctx context.Context, id string) error
	}); ok && r.URL.Query().Get("force") == "true" {
		del = f.DeleteNodeForce
	}
	if err := del(r.Context(), id); errors.Is(err, store.ErrNodeHoldsData) {
		writeError(w, http.StatusConflict, fmt.Sprintf("node %q still holds a database copy or a model; remove it first", id))
		return
	} else if errors.Is(err, store.ErrNodeHostsReplicas) {
		writeError(w, http.StatusConflict, fmt.Sprintf("node %q still holds replicas of a spread service; let the service move them first", id))
		return
	} else if errors.Is(err, store.ErrNodeHasSpreadCleanup) {
		writeError(w, http.StatusConflict, fmt.Sprintf("node %q still has spread cleanup pending; let the rollout finish, or retry with ?force=true to drop the cleanup rows", id))
		return
	} else if err != nil {
		rt.internalError(w, "api: delete node failed", err, slog.String("node_id", id))
		return
	}
	if rt.nodeCerts.sessions != nil {
		rt.nodeCerts.sessions.Disconnect(id)
	}
	w.WriteHeader(http.StatusNoContent)
}

// setNodeWorkloadsRequest is the body PUT /api/v1/nodes/{id}/workloads
// expects. Both fields are required, not individually optional/nil-able
// PATCH-style fields: a caller always states the node's complete
// intended capability set in one call, the same "full replace, not a
// partial merge" shape handleSetAppNode's own node_id field already
// uses for placement, so there is never an ambiguous "field omitted,
// leave unchanged" case to reason about.
type setNodeWorkloadsRequest struct {
	AcceptsAppWorkloads   bool `json:"accepts_app_workloads"`
	AcceptsBuildWorkloads bool `json:"accepts_build_workloads"`
}

// handleSetNodeWorkloads handles PUT /api/v1/nodes/{id}/workloads:
// the only way a node's workload capability changes.
// This is what internal/build.SelectBuildNode's node list ultimately
// reflects (via cmd/levelrail's wiring), so toggling
// accepts_build_workloads here is what actually opts a node in or out
// of dedicated build-node consideration.
func (rt *Router) handleSetNodeWorkloads(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req setNodeWorkloadsRequest
	if !decodeReq(w, r, &req) {
		return
	}

	if n, gerr := rt.nodes.GetNode(r.Context(), id); gerr == nil && n.Role == store.NodeRoleClusterAgent {
		writeCodedError(w, http.StatusConflict, errCodeNodeClusterAgent, "node only serves a kubernetes cluster and cannot take workloads")
		return
	}
	if err := rt.nodes.UpdateNodeWorkloads(r.Context(), id, req.AcceptsAppWorkloads, req.AcceptsBuildWorkloads); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set node workloads failed", err, slog.String("node_id", id))
		return
	}

	n, err := rt.nodes.GetNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: set node workloads: reload after update failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNodeResource(*n))
}

// setNodeRegionRequest is the body PUT /api/v1/nodes/{id}/region expects.
// Every field is optional: an omitted field keeps its stored value.
type setNodeRegionRequest struct {
	Region   *string `json:"region,omitempty"`
	Provider *string `json:"provider,omitempty"`
	Zone     *string `json:"zone,omitempty"`
}

// maxNodeLabelLen bounds a failure-domain label so a node row stays small.
const maxNodeLabelLen = 64

func validNodeLabel(v string) bool { return len(v) <= maxNodeLabelLen }

// handleSetNodeRegion handles PUT /api/v1/nodes/{id}/region: the only way
// a node's failure-domain labels (region, provider, zone) change. Free text,
// no fixed list validated against.
func (rt *Router) handleSetNodeRegion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	var req setNodeRegionRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if (req.Region != nil && !validNodeLabel(*req.Region)) || (req.Provider != nil && !validNodeLabel(*req.Provider)) || (req.Zone != nil && !validNodeLabel(*req.Zone)) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("labels must be at most %d characters", maxNodeLabelLen))
		return
	}

	cur, err := rt.nodes.GetNode(r.Context(), id)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set node region: load failed", err, slog.String("node_id", id))
		return
	}
	provider, region, zone := cur.Provider, cur.Region, cur.Zone
	if req.Region != nil {
		region = strings.TrimSpace(*req.Region)
	}
	if req.Provider != nil {
		provider = strings.TrimSpace(*req.Provider)
	}
	if req.Zone != nil {
		zone = strings.TrimSpace(*req.Zone)
	}

	if err := rt.nodes.UpdateNodeFailureDomain(r.Context(), id, provider, region, zone); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set node region failed", err, slog.String("node_id", id))
		return
	}

	n, err := rt.nodes.GetNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: set node region: reload after update failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNodeResource(*n))
}

// handleCordonNode handles POST /api/v1/nodes/{id}/cordon: marks
// id unschedulable for new placements without evacuating
// anything already running there (store.SetNodeSchedulable's own doc
// comment). Idempotent: cordoning an already-cordoned node is a
// successful no-op, matching UpdateNodeStatus's own tolerance for
// setting a status a node is already in.
func (rt *Router) handleCordonNode(w http.ResponseWriter, r *http.Request) {
	rt.setNodeSchedulable(w, r, false)
}

// handleUncordonNode handles POST /api/v1/nodes/{id}/uncordon: the
// inverse of handleCordonNode.
func (rt *Router) handleUncordonNode(w http.ResponseWriter, r *http.Request) {
	rt.setNodeSchedulable(w, r, true)
}

func (rt *Router) setSchedulable(ctx context.Context, id string, schedulable bool) error {
	if schedulable {
		return rt.openNodeForApps(ctx, id)
	}
	return rt.nodes.SetNodeSchedulable(ctx, id, false)
}

func (rt *Router) setNodeSchedulable(w http.ResponseWriter, r *http.Request, schedulable bool) {
	id := r.PathValue("id")
	if n, gerr := rt.nodes.GetNode(r.Context(), id); schedulable && gerr == nil && n.Role == store.NodeRoleClusterAgent {
		writeCodedError(w, http.StatusConflict, errCodeNodeClusterAgent, "node only serves a kubernetes cluster and cannot be uncordoned")
		return
	}
	err := rt.setSchedulable(r.Context(), id, schedulable)
	if errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if errors.Is(err, errNodeServerDeleting) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		rt.internalError(w, "api: set node schedulable failed", err, slog.String("node_id", id), slog.Bool("schedulable", schedulable))
		return
	}

	rt.changes.Publish(changeNodes, id)
	n, err := rt.nodes.GetNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: set node schedulable: reload after update failed", err, slog.String("node_id", id))
		return
	}
	res := toNodeResource(*n)
	res.Lifecycle = rt.oneNodeLifecycle(r.Context(), *n)
	writeJSON(w, http.StatusOK, res)
}

// drainNodeResponse reports what a drain actually moved, and what it
// didn't: "what happens if moving service 2 of 3 off a node fails
// partway through" is the reconciler-adjacent case to cover here,
// and the answer has to be
// visible to the caller, not just to a log line. A partial failure is
// not fatal to the request (StatusMultiStatus, not 500): everything that
// did move stays moved, and Errors names exactly what didn't so an
// operator can retry just that resource, e.g. via
// PUT /api/v1/apps/{name}/node directly.
type drainNodeResponse struct {
	// TargetNodeID is the explicit override from the request. Left ""
	// when target_node_id was omitted, since per-resource auto-placement
	// (see AutoPlaced) may send different resources to different nodes.
	TargetNodeID string `json:"target_node_id"`
	// AutoPlaced is true when target_node_id was omitted and simple
	// spread scheduling (selectLeastLoadedNodeExcluding, scheduling.go)
	// picked at least one resource's destination itself, the same signal
	// appResource.AutoPlaced/databaseResource.AutoPlaced give for create.
	// An explicit target_node_id always leaves this false.
	AutoPlaced     bool     `json:"auto_placed,omitempty"`
	MovedServices  []string `json:"moved_services"`
	MovedDatabases []string `json:"moved_databases"`
	Errors         []string `json:"errors,omitempty"`
	// Warnings lists checks that could not run (e.g. models could not be
	// listed), so a 207 with no errors still says the drain may be incomplete.
	Warnings []string `json:"warnings,omitempty"`
	// Blocked names apps left on the node because no GPU node can host
	// them, with the per-node reason.
	Blocked []drainBlocked `json:"blocked,omitempty"`
}

// handleDrainNode handles POST /api/v1/nodes/{id}/drain?target_node_id=:
// moves every service and database currently placed on id off it,
// reusing UpdateServiceNode/UpdateDatabaseNode one resource at a time
// rather than inventing a second placement mechanism. This is the only
// supported way to clear a node's placements before deleting it
// (handleDeleteNode's own doc comment).
//
// An explicit target_node_id sends every resource to that one node, same
// as before. Omitted entirely, each resource gets its own pick from
// simple spread scheduling (selectLeastLoadedNodeExcluding, scheduling.go)
// instead of piling everything onto the local node, so draining actually
// spreads load across whatever else is registered and eligible.
//
// One failure does not stop the rest: the same "one broken resource
// must not block others" principle cmd/levelrail's dynamicSource already
// applies to reconcile passes, applied here to a bulk placement change.
// Each resource is attempted independently and its own outcome recorded
// in the response. After each successful move, the resource's container
// on id (the node being drained) is torn down in the background, the
// same teardownServiceContainers/teardownDatabaseContainer call
// handleSetAppNode/handleSetDatabaseNode make.
func (rt *Router) handleDrainNode(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("dry_run") == "true" {
		rt.previewNodeDrain(w, r)
		return
	}
	if rt.refuseDrainBudget(w, r) {
		return
	}
	if rt.multiNode != nil {
		rt.handleStartDrain(w, r)
		return
	}
	id := r.PathValue("id")
	targetSpecified := r.URL.Query().Has("target_node_id")
	targetNodeID := rt.pinnedNodeID(r.URL.Query().Get("target_node_id"))

	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: drain node: look up node failed", err, slog.String("node_id", id))
		return
	}

	if targetSpecified {
		if err := rt.authorizePlacementTarget(r, targetNodeID); err != nil {
			switch {
			case errors.Is(err, store.ErrNodeNotFound):
				writeError(w, http.StatusBadRequest, "unknown target_node_id")
			case errors.Is(err, errNodeCordoned):
				writeError(w, http.StatusBadRequest, "target node is cordoned and not accepting new placements")
			default:
				rt.internalError(w, "api: drain node: validate target failed", err, slog.String("node_id", id), slog.String("target_node_id", targetNodeID))
			}
			return
		}
	}

	services, err := rt.apps.ListDesiredServicesByNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: drain node: list services failed", err, slog.String("node_id", id))
		return
	}
	databases, err := rt.databases.ListDesiredDatabasesByNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: drain node: list databases failed", err, slog.String("node_id", id))
		return
	}

	resp := drainNodeResponse{
		TargetNodeID:   targetNodeID,
		MovedServices:  make([]string, 0, len(services)),
		MovedDatabases: make([]string, 0, len(databases)),
	}

	placer := &drainPlacer{rt: rt, fromID: id, explicit: targetSpecified, target: targetNodeID}

	for _, svc := range services {
		if hold, err := rt.placementHold(r.Context(), svc); err != nil {
			rt.logger.Error("api: drain node: look for volume work failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("service", svc.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("service %s: %s", svc.Name, err.Error()))
			continue
		} else if hold != "" {
			resp.Blocked = append(resp.Blocked, drainBlocked{Kind: "app", Name: svc.Name, Reason: hold})
			resp.Errors = append(resp.Errors, fmt.Sprintf("service %s: %s", svc.Name, hold))
			continue
		}
		var claim *gpu.Claim
		if c, ok := models.ServiceClaim(svc); ok {
			claim = &c
		}
		target, err := placer.next(r.Context(), claim, drainRef{kind: store.NodeMoveKindApp, name: svc.Name, needs: serviceRequests(svc.Resources, svc.Replicas)})
		var blocked *errNoGPUTarget
		if errors.As(err, &blocked) {
			resp.Blocked = append(resp.Blocked, drainBlocked{Kind: "app", Name: svc.Name, Reason: blocked.reason})
			resp.Errors = append(resp.Errors, fmt.Sprintf("service %s: %s", svc.Name, blocked.reason))
			continue
		}
		if err != nil {
			rt.logger.Error("api: drain node: select placement failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("service", svc.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("service %s: %s", svc.Name, err.Error()))
			continue
		}
		if err := rt.apps.UpdateServiceNode(r.Context(), svc.Name, target); err != nil {
			rt.logger.Error("api: drain node: move service failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("service", svc.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("service %s: %s", svc.Name, err.Error()))
			continue
		}
		placer.commit(r.Context())
		resp.MovedServices = append(resp.MovedServices, svc.Name)
		rt.teardownServiceContainers(svc.Name, id)
	}
	for _, d := range databases {
		// The old container is removed below, so no restore or import may be using it.
		release, busy, err := rt.tryHoldDatabase(r.Context(), d.Name)
		if err != nil {
			rt.logger.Error("api: drain node: hold database failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("database", d.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("database %s: %s", d.Name, err.Error()))
			continue
		}
		if busy != "" {
			resp.Blocked = append(resp.Blocked, drainBlocked{Kind: "database", Name: d.Name, Reason: busy})
			resp.Errors = append(resp.Errors, fmt.Sprintf("database %s: %s", d.Name, busy))
			continue
		}
		target, err := placer.next(r.Context(), nil, drainRef{kind: store.NodeMoveKindDatabase, name: d.Name})
		if err != nil {
			rt.logger.Error("api: drain node: select placement failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("database", d.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("database %s: %s", d.Name, err.Error()))
			release()
			continue
		}
		if err := rt.databases.UpdateDatabaseNode(r.Context(), d.Name, target); err != nil {
			rt.logger.Error("api: drain node: move database failed", slog.String("error", err.Error()), slog.String("node_id", id), slog.String("database", d.Name))
			resp.Errors = append(resp.Errors, fmt.Sprintf("database %s: %s", d.Name, err.Error()))
			release()
			continue
		}
		placer.commit(r.Context())
		resp.MovedDatabases = append(resp.MovedDatabases, d.Name)
		rt.teardownDatabaseContainer(d.Name, id)
		release()
	}

	resp.AutoPlaced = placer.autoPlaced
	modelBlocks, modelErr := rt.drainModelBlocks(r.Context(), id)
	if modelErr != nil {
		resp.Warnings = append(resp.Warnings, "models on this node could not be checked: "+modelErr.Error())
	}
	for _, b := range modelBlocks {
		resp.Blocked = append(resp.Blocked, b)
		resp.Errors = append(resp.Errors, fmt.Sprintf("model %s: %s", b.Name, b.Reason))
	}
	status := http.StatusOK
	if len(resp.Errors) > 0 || len(resp.Warnings) > 0 {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, resp)
}

// nodeHealthControllerName mirrors applicationControllerName's own
// convention (deploys.go), naming internal/reconcile/nodehealth's own
// "node-health/" + nodeID Name() format as a plain string here rather
// than importing that package, the same "don't pull a runtime-heavy
// package in just for a string format" reasoning applicationControllerName's
// own doc comment already gives.
func nodeHealthControllerName(nodeID string) string {
	return "node-health/" + nodeID
}

// handleGetNodeHealth handles GET /api/v1/nodes/{id}/health:
// surfaces internal/reconcile/nodehealth's stored Heartbeat
// condition for this node, the identical "read reconcile_status, this
// handler computes nothing itself" shape handleDeployHistory
// (deploys.go) already established for applications. A node whose
// health controller hasn't reconciled yet (freshly enrolled, before the
// engine's first pass) gets an empty list, not an error, the same "nil
// until first reconcile" behavior GetConditions already documents.
func (rt *Router) handleGetNodeHealth(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: get node health: look up node failed", err, slog.String("node_id", id))
		return
	}

	conditions, err := rt.deploys.GetConditions(r.Context(), nodeHealthControllerName(id))
	if err != nil {
		rt.internalError(w, "api: get node health failed", err, slog.String("node_id", id))
		return
	}
	writeJSON(w, http.StatusOK, conditions)
}

// createNodeJoinTokenResponse is a join token's one and only appearance
// in plaintext, the same "shown once, never recoverable again" shape
// createTokenResponse (tokens.go) already established for API tokens.
type createNodeJoinTokenResponse struct {
	Token            string        `json:"token"`
	ExpiresAt        time.Time     `json:"expires_at"`
	CAFingerprint    string        `json:"ca_fingerprint,omitempty"`
	ControlPlaneAddr string        `json:"control_plane_addr,omitempty"`
	JoinCommands     *joinCommands `json:"join_commands,omitempty"`
}

// handleCreateNodeJoinToken handles POST /api/v1/nodes/join-tokens:
// mints a one-time token an agent redeems at enrollment, returned with
// the agent CA fingerprint the agent should pin.
func (rt *Router) handleCreateNodeJoinToken(w http.ResponseWriter, r *http.Request) {
	var req createNodeJoinTokenRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	addr := req.ControlPlaneAddr
	if addr == "" {
		addr = rt.defaultControlPlaneAddr()
	}
	if addr != "" && !controlPlaneAddrRe.MatchString(addr) {
		writeError(w, http.StatusBadRequest, "control_plane_addr must be host:port")
		return
	}
	if req.NodeName != "" && !nodeProvisionNameRe.MatchString(req.NodeName) {
		writeError(w, http.StatusBadRequest, "node_name must be lowercase letters, digits and dashes, starting with a letter")
		return
	}
	domain, err := validJoinDomain(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Mesh {
		if problem := rt.meshHubHostProblem(r.Context(), rt.advertiseHost()); problem != "" {
			writeError(w, http.StatusBadRequest, problem)
			return
		}
	}
	tier, err := joinBuildTrust(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := rt.mintNodeJoinTokenTier(r.Context(), rt.joinTokenTTLFor(r.Context(), false), tier, rt.personalBuilderOwner(r, tier))
	if err != nil {
		rt.internalError(w, "api: create node join token failed", err)
		return
	}
	resp := createNodeJoinTokenResponse{Token: rec.plaintext, ExpiresAt: rec.expiresAt, CAFingerprint: rt.agentCAFingerprint, ControlPlaneAddr: addr}
	if addr != "" {
		cmds := rt.buildJoinCommands(r.Context(), addr, rec.plaintext, rt.agentCAFingerprint, req.NodeName, req.Mesh || rt.mesh != nil, domain)
		resp.JoinCommands = &cmds
	}
	writeJSON(w, http.StatusCreated, resp)
}

// mintedJoinToken is mintNodeJoinToken's result: the plaintext token
// (never recoverable again once this call returns) plus the expiry
// every caller needs to surface.
type mintedJoinToken struct {
	id        string
	plaintext string
	expiresAt time.Time
}

// mintNodeJoinToken is handleCreateNodeJoinToken's own logic, factored
// out so node_provision.go's handleCreateNodeProvision calls the exact
// same minting path instead of a second implementation of it, passing
// its own longer TTL (nodeProvisionJoinTokenTTL) rather than
// nodeJoinTokenTTL.
func (rt *Router) mintNodeJoinToken(ctx context.Context, ttl time.Duration) (mintedJoinToken, error) {
	return rt.mintNodeJoinTokenTier(ctx, ttl, store.BuildTrustServer, "")
}

// joinBuildTrust resolves the tier a new join token carries; personal needs an explicit builder intent.
func joinBuildTrust(req createNodeJoinTokenRequest) (string, error) {
	tier := req.BuildTrust
	if tier == "" {
		tier = store.BuildTrustServer
		if req.Builder {
			tier = store.BuildTrustPersonal
		}
	}
	if !store.ValidBuildTrust(tier) {
		return "", errors.New("build_trust must be server, managed or personal")
	}
	if tier == store.BuildTrustPersonal && !req.Builder {
		return "", errors.New("build_trust personal requires builder: true")
	}
	if req.Builder && tier != store.BuildTrustPersonal {
		return "", errors.New("builder: true requires build_trust personal")
	}
	return tier, nil
}

func (rt *Router) mintNodeJoinTokenTier(ctx context.Context, ttl time.Duration, tier, ownerID string) (mintedJoinToken, error) {
	plaintext, err := randomToken()
	if err != nil {
		return mintedJoinToken{}, fmt.Errorf("generate token: %w", err)
	}
	id, err := randomNodeJoinTokenID()
	if err != nil {
		return mintedJoinToken{}, fmt.Errorf("generate id: %w", err)
	}

	now := time.Now()
	rec := store.NodeJoinToken{
		ID:         id,
		TokenHash:  hashToken(plaintext),
		CreatedAt:  now,
		ExpiresAt:  now.Add(ttl),
		BuildTrust: tier,
		OwnerID:    ownerID,
	}
	if err := rt.nodes.SaveNodeJoinToken(ctx, rec); err != nil {
		return mintedJoinToken{}, fmt.Errorf("save: %w", err)
	}
	return mintedJoinToken{id: id, plaintext: plaintext, expiresAt: rec.ExpiresAt}, nil
}

// randomNodeJoinTokenID generates a short, URL-safe, non-secret
// identifier for a join-token row, the exact shape randomTokenID
// (tokens.go) already establishes for API tokens, duplicated rather than
// shared: the two ID spaces are for genuinely different resources and
// nothing depends on them being interchangeable.
func randomNodeJoinTokenID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate node join token id: %w", err)
	}
	return "njt_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// nodeByName finds a node by its unique name.
func (rt *Router) nodeByName(ctx context.Context, name string) (*store.Node, error) {
	all, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].Name == name {
			return &all[i], nil
		}
	}
	return nil, store.ErrNodeNotFound
}

// namedInMessage caps how many names an error message lists.
const namedInMessage = 5

// namedSample renders " (a, b)", or "" when there is nothing to name.
func namedSample(names []string) string {
	if len(names) == 0 {
		return ""
	}
	if len(names) > namedInMessage {
		return fmt.Sprintf(" (%s and %d more)", strings.Join(names[:namedInMessage], ", "), len(names)-namedInMessage)
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// fillNodeWorkloads adds the placed apps and databases and the labels to a
// single-node response; a failed lookup leaves the field empty.
func (rt *Router) fillNodeWorkloads(ctx context.Context, res *nodeResource) {
	if svcs, err := rt.apps.ListDesiredServicesByNode(ctx, res.ID); err == nil {
		for _, s := range svcs {
			res.PlacedApps = append(res.PlacedApps, s.Name)
		}
	}
	if dbs, err := rt.databases.ListDesiredDatabasesByNode(ctx, res.ID); err == nil {
		for _, d := range dbs {
			res.PlacedDatabases = append(res.PlacedDatabases, d.Name)
		}
	}
	if rt.multiNode != nil {
		if labels, err := rt.multiNode.store.GetNodeLabels(ctx, res.ID); err == nil && len(labels) > 0 {
			res.Labels = labels
		}
		if taints, err := rt.multiNode.store.GetNodeTaints(ctx, res.ID); err == nil && len(taints) > 0 {
			res.Taints = toPlacementTaints(taints)
		}
	}
}
