package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Setting keys for build placement. All apply live; env only seeds the default.
const (
	KeyBuildPlacementOrder       = "build.placement.order"
	KeyBuildPlacementDefaultNode = "build.placement.default_node"
	KeyBuildControlPlanePolicy   = "build.control_plane_policy"

	buildPlacementMaxEntries = 64
	buildPlacementIDMax      = 128
)

func init() {
	cat := runtimesettings.CategoryDeploys
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyBuildPlacementOrder, Category: cat, Kind: runtimesettings.KindStringList, Default: "",
		Env: "APP_BUILD_PLACEMENT_ORDER", Apply: runtimesettings.ApplyLive,
		CheckItem:   checkPlacementID,
		Title:       "Build placement order",
		Description: "Ordered node ids that build first to last (control_plane stands for the control plane). Nodes not listed rank after the listed ones using the runner choice. Empty keeps today's routing. Read on every build.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyBuildPlacementDefaultNode, Category: cat, Kind: runtimesettings.KindString, Default: "",
		Env: "APP_BUILD_PLACEMENT_DEFAULT_NODE", Apply: runtimesettings.ApplyLive,
		CheckValue:  checkPlacementID,
		Title:       "Default build node",
		Description: "Node id preferred for builds while it is online, usable and fits the build. Empty means none. Read on every build.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyBuildControlPlanePolicy, Category: cat, Kind: runtimesettings.KindString,
		Default: build.ControlPlaneLastResort, Env: "APP_BUILD_CONTROL_PLANE_POLICY", Apply: runtimesettings.ApplyLive,
		AllowedStrings: []string{build.ControlPlaneLastResort, build.ControlPlaneNever, build.ControlPlaneAllow},
		Title:          "Control plane builds",
		Description:    "last_resort builds on the control plane only when no build node can take the job. never refuses the build instead, so production apps are not burdened. allow ranks the control plane in the build placement order. Read on every build.",
	})
}

func checkPlacementID(canonical string) error {
	if len(canonical) > buildPlacementIDMax || strings.ContainsAny(canonical, " \t\n") {
		return fmt.Errorf("a node id is at most %d characters without spaces", buildPlacementIDMax)
	}
	return nil
}

func checkPlacementOrder(canonical string) error {
	if canonical == "" {
		return nil
	}
	items := strings.Split(canonical, ",")
	if len(items) > buildPlacementMaxEntries {
		return fmt.Errorf("at most %d entries", buildPlacementMaxEntries)
	}
	seen := map[string]bool{}
	for _, it := range items {
		if err := checkPlacementID(it); err != nil || it == "" {
			return fmt.Errorf("each entry is a node id without spaces")
		}
		if seen[it] {
			return fmt.Errorf("node %q is listed twice", it)
		}
		seen[it] = true
	}
	return nil
}

// placementPolicy reads the live placement settings into the routing policy.
func placementPolicy(ctx context.Context, svc *runtimesettings.Service, p build.Policy) build.Policy {
	p.PlacementOrder = svc.List(ctx, KeyBuildPlacementOrder)
	p.DefaultNode = strings.TrimSpace(svc.String(ctx, KeyBuildPlacementDefaultNode))
	p.ControlPlane = build.ParseControlPlanePolicy(svc.String(ctx, KeyBuildControlPlanePolicy))
	p.ControlPlaneArch = build.HostPlatform()
	return p
}

type buildPlacementNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	Arch       string `json:"arch,omitempty"`
	SlotsUsed  int    `json:"slots_used"`
	SlotsTotal int    `json:"slots_total"`
	Position   int    `json:"position"`
	Listed     bool   `json:"listed"`
	Default    bool   `json:"default"`
	Elastic    bool   `json:"elastic,omitempty"`
}

type buildPlacementResponse struct {
	Order              []string             `json:"order"`
	DefaultNode        string               `json:"default_node"`
	ControlPlanePolicy string               `json:"control_plane_policy"`
	Nodes              []buildPlacementNode `json:"nodes"`
}

type setBuildPlacementRequest struct {
	Order              []string `json:"order"`
	DefaultNode        string   `json:"default_node"`
	ControlPlanePolicy string   `json:"control_plane_policy"`
}

// placementKind names a node for display: control plane, cloud, mac or linux.
func placementKind(n build.NodeInfo) string {
	switch {
	case n.Local:
		return build.PlacementControlPlane
	case strings.HasPrefix(n.Arch, "darwin"):
		return "mac"
	case n.Labels["provider"] != "" || n.Labels["cloud"] != "":
		return "cloud"
	}
	return "linux"
}

func placementStatus(n build.NodeInfo) string {
	switch {
	case n.Draining:
		return "sleeping"
	case !n.Local && !n.Online:
		return "offline"
	}
	return "online"
}

// placementID is the order entry for a node: the control plane has a fixed token, others their id.
func placementID(n build.NodeInfo) string {
	if n.Local {
		return build.PlacementControlPlane
	}
	return n.ID
}

func (rt *Router) buildPlacementView(ctx context.Context) buildPlacementResponse {
	resp := buildPlacementResponse{Order: []string{}, ControlPlanePolicy: build.ControlPlaneLastResort, Nodes: []buildPlacementNode{}}
	if rs := rt.RuntimeSettings(); rs != nil {
		resp.Order = nonNilStrings(rs.List(ctx, KeyBuildPlacementOrder))
		resp.DefaultNode = strings.TrimSpace(rs.String(ctx, KeyBuildPlacementDefaultNode))
		resp.ControlPlanePolicy = build.ParseControlPlanePolicy(rs.String(ctx, KeyBuildControlPlanePolicy))
	}
	nodes := rt.buildRunnerList(ctx)
	byID := map[string]build.NodeInfo{}
	for _, n := range nodes {
		byID[placementID(n)] = n
	}
	add := func(id string, n build.NodeInfo, pos int) {
		name := n.Name
		if name == "" {
			name = id
		}
		resp.Nodes = append(resp.Nodes, buildPlacementNode{
			ID: id, Name: name, Kind: placementKind(n), Status: placementStatus(n), Arch: n.Arch,
			SlotsUsed: n.SlotsUsed, SlotsTotal: n.SlotsTotal, Position: pos, Listed: pos > 0, Default: id == resp.DefaultNode, Elastic: n.Elastic,
		})
	}
	listed := map[string]bool{}
	for i, id := range resp.Order {
		if n, ok := byID[id]; ok {
			listed[id] = true
			add(id, n, i+1)
		}
	}
	for _, n := range nodes {
		if id := placementID(n); !listed[id] {
			add(id, n, 0)
		}
	}
	return resp
}

// handleGetBuildPlacement handles GET /api/v1/builds/placement.
func (rt *Router) handleGetBuildPlacement(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.buildPlacementView(r.Context()))
}

// validatePlacement returns why a placement request is invalid, empty when it is fine.
func (rt *Router) validatePlacement(ctx context.Context, req setBuildPlacementRequest) string {
	known := map[string]bool{build.PlacementControlPlane: true}
	for _, n := range rt.buildRunnerList(ctx) {
		known[placementID(n)] = true
	}
	switch req.ControlPlanePolicy {
	case build.ControlPlaneLastResort, build.ControlPlaneNever, build.ControlPlaneAllow:
	default:
		return "control_plane_policy must be last_resort, never or allow"
	}
	if err := checkPlacementOrder(strings.Join(req.Order, ",")); err != nil {
		return "order: " + err.Error()
	}
	for _, id := range req.Order {
		if !known[id] {
			return fmt.Sprintf("order: unknown node %q", id)
		}
	}
	if req.DefaultNode != "" && !known[req.DefaultNode] {
		return fmt.Sprintf("default_node: unknown node %q", req.DefaultNode)
	}
	if slices.Contains(req.Order, build.PlacementControlPlane) && req.ControlPlanePolicy == build.ControlPlaneNever {
		return "order lists the control plane but control_plane_policy is never"
	}
	return ""
}

// handleSetBuildPlacement handles PUT /api/v1/builds/placement; every value is validated before any is saved.
func (rt *Router) handleSetBuildPlacement(w http.ResponseWriter, r *http.Request) {
	rs := rt.RuntimeSettings()
	if rs == nil {
		writeError(w, http.StatusNotImplemented, "runtime settings are not available on this control plane")
		return
	}
	var req setBuildPlacementRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ControlPlanePolicy == "" {
		req.ControlPlanePolicy = build.ControlPlaneLastResort
	}
	if req.Order == nil {
		req.Order = []string{}
	}
	ctx := r.Context()
	if msg := rt.validatePlacement(ctx, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	raw := map[string]any{
		KeyBuildPlacementOrder:       req.Order,
		KeyBuildPlacementDefaultNode: req.DefaultNode,
		KeyBuildControlPlanePolicy:   req.ControlPlanePolicy,
	}
	keys := []string{KeyBuildPlacementOrder, KeyBuildPlacementDefaultNode, KeyBuildControlPlanePolicy}
	encoded := map[string]json.RawMessage{}
	for _, k := range keys {
		b, _ := json.Marshal(raw[k])
		if _, err := rs.ValidateForWrite(ctx, k, b, runtimesettings.WriteOptions{}); err != nil {
			writeError(w, http.StatusBadRequest, k+": "+err.Error())
			return
		}
		encoded[k] = b
	}
	for _, k := range keys {
		before, err := rs.Get(ctx, k)
		if err != nil {
			rt.internalError(w, "api: save build placement failed", err)
			return
		}
		after, err := rs.Set(ctx, k, encoded[k], rt.eventActor(r))
		if err != nil {
			rt.internalError(w, "api: save build placement failed", err)
			return
		}
		rt.recordSettingChange(r, before, after)
	}
	writeJSON(w, http.StatusOK, rt.buildPlacementView(ctx))
}

// doctorCheckBuildPlacement warns about a never policy with no online build node or an order naming a deleted node.
func (rt *Router) doctorCheckBuildPlacement(ctx context.Context) doctorCheckResource {
	const code, name = "build_placement", "Build placement"
	rs := rt.RuntimeSettings()
	if rs == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "Runtime settings are not available."}
	}
	view := rt.buildPlacementView(ctx)
	known := map[string]bool{}
	online := false
	for _, n := range view.Nodes {
		known[n.ID] = true
		online = online || (n.Kind != build.PlacementControlPlane && n.Status == "online")
	}
	var missing []string
	for _, id := range append([]string{view.DefaultNode}, view.Order...) {
		if id != "" && !known[id] && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	switch {
	case view.ControlPlanePolicy == build.ControlPlaneNever && !online:
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn,
			Message: "Builds are refused: the control plane may not build and no build node is online.",
			Fix:     "Bring a build node online or set build.control_plane_policy to last_resort."}
	case len(missing) > 0:
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn,
			Message: "The build placement names nodes that no longer exist: " + strings.Join(missing, ", "),
			Fix:     "Remove them with the CLI command builds placement set."}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "Build placement is consistent."}
}
