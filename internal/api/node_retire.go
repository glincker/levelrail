package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// retireCloudServer is the one cloud server this control plane created for a node.
type retireCloudServer struct {
	ProvisionID string `json:"provision_id"`
	Provider    string `json:"provider"`
	Region      string `json:"region"`
	Name        string `json:"name"`
	ServerID    string `json:"server_id"`
	IPAddress   string `json:"ip_address"`
	// Gone means an earlier run already deleted it at the provider, so only the node record is left.
	Gone bool `json:"gone,omitempty"`
}

type retireVolume struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	// MovedFrom is "kind/name" when a finished move left this copy behind.
	MovedFrom string `json:"moved_from,omitempty"`
}

// nodeRetireCheck is what stands between a node and its removal. Unknown is never reported as empty.
type nodeRetireCheck struct {
	CloudServer *retireCloudServer `json:"cloud_server,omitempty"`
	// CloudProblem says why a cloud server that may belong to the node cannot be matched exactly.
	CloudProblem string `json:"cloud_problem,omitempty"`
	// Replicas are the apps with a copy here whose home is another node; a drain does not move them.
	Replicas   []string       `json:"replicas"`
	Containers []string       `json:"containers"`
	Volumes    []retireVolume `json:"volumes"`
	// Moving names a move that is still running to or from the node.
	Moving string `json:"moving,omitempty"`
	// Unverified says why containers and volumes could not be read; the lists then prove nothing.
	Unverified string `json:"unverified,omitempty"`
}

// blocker is the first reason the server must not be destroyed right now, empty when it is proven empty.
func (c nodeRetireCheck) blocker() string {
	// ref: 18ad44290616
	names := make([]string, 0, len(c.Volumes))
	for _, v := range c.Volumes {
		names = append(names, v.Name)
	}
	switch {
	case c.CloudProblem != "":
		return c.CloudProblem
	case c.CloudServer == nil:
		return "no cloud server created here is recorded for this node"
	case c.Moving != "":
		return c.Moving
	case len(c.Replicas) > 0:
		return "the node still holds replicas" + namedSample(c.Replicas)
	case c.Unverified != "":
		return "the server could not be checked: " + c.Unverified
	case len(c.Containers) > 0:
		return "the server still has containers" + namedSample(c.Containers)
	case len(names) > 0:
		return "the server still has volumes" + namedSample(names)
	}
	return ""
}

func (rt *Router) checkNodeRetire(ctx context.Context, n *store.Node) (nodeRetireCheck, error) {
	out := nodeRetireCheck{Replicas: []string{}, Containers: []string{}, Volumes: []retireVolume{}}
	var err error
	if out.CloudServer, out.CloudProblem, err = rt.matchCloudServer(ctx, n); err != nil {
		return out, err
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out, fmt.Errorf("list services: %w", err)
	}
	for _, s := range services {
		if s.NodeID != n.ID && slices.Contains(s.ReplicaNodes, n.ID) {
			out.Replicas = append(out.Replicas, s.Name)
		}
	}
	moves, err := rt.finishedAndRunningMoves(ctx)
	if err != nil {
		return out, err
	}
	for _, m := range moves {
		if m.Status == store.NodeMoveStatusRunning && (m.FromNodeID == n.ID || m.ToNodeID == n.ID) {
			out.Moving = fmt.Sprintf("a move of %s %s to or from this node is still running", m.Kind, m.Resource)
			break
		}
	}
	if out.CloudServer != nil && out.CloudServer.Gone {
		return out, nil
	}
	if err := rt.readRetireLeftovers(ctx, n.ID, &out); err != nil {
		// The cause can carry host detail, so the log has it and the caller gets a plain reason.
		rt.logger.Warn("api: node retire: server not checked", slog.String("node_id", n.ID), slog.String("error", err.Error()))
		out.Unverified = "its agent did not answer or cannot list containers and volumes"
	}
	return out, nil
}

// readRetireLeftovers lists every container except the agent, and every volume, that is on the server now.
func (rt *Router) readRetireLeftovers(ctx context.Context, nodeID string, out *nodeRetireCheck) error {
	if rt.execRuntime == nil {
		return errors.New("remote servers are not configured")
	}
	runtime, err := rt.execRuntime(nodeID)
	if err != nil {
		return fmt.Errorf("reach server: %w", err)
	}
	if runtime == nil {
		return errors.New("no runtime for this server")
	}
	lctx, cancel := context.WithTimeout(ctx, leftoverVolumeTimeout())
	defer cancel()
	containers, err := runtime.ListByPrefix(lctx, "")
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	vols, err := rt.listVolumesOn(ctx, nodeID)
	if err != nil {
		return fmt.Errorf("list volumes: %w", err)
	}
	use, err := rt.volumeUse(ctx, "", "")
	if err != nil {
		return err
	}
	agent := rt.brand.AgentName()
	for _, c := range containers {
		if c.Name != agent {
			out.Containers = append(out.Containers, c.Name)
		}
	}
	for _, v := range vols {
		row := retireVolume{Name: v.Name}
		if v.SizeBytes >= 0 {
			size := v.SizeBytes
			row.SizeBytes = &size
		}
		if m, ok := use.moved[volumeTarget{node: nodeID, name: v.Name}]; ok && !use.heldOn(v.Name, nodeID) {
			row.MovedFrom = m.kind + "/" + m.resource
		}
		out.Volumes = append(out.Volumes, row)
	}
	slices.Sort(out.Containers)
	slices.SortFunc(out.Volumes, func(a, b retireVolume) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

// matchCloudServer finds the server created for n. The recorded node id alone is not proof, since it was
// linked by name, so the agent must also connect from the address the provider gave that server.
func (rt *Router) matchCloudServer(ctx context.Context, n *store.Node) (*retireCloudServer, string, error) {
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list node provisions: %w", err)
	}
	var live, gone []store.NodeProvision
	for _, p := range rows {
		switch {
		case p.NodeID == n.ID && p.Status == store.NodeProvisionStatusDestroyed:
			gone = append(gone, p)
		case p.NodeID == n.ID:
			live = append(live, p)
		case p.NodeID == "" && p.Name == n.Name && p.Status != store.NodeProvisionStatusDestroyed && !n.CreatedAt.Before(p.CreatedAt):
			return nil, fmt.Sprintf("provision %s has the same name but is not linked to this node yet, look at it first: nodes provisions show %s", p.ID, p.ID), nil
		}
	}
	if len(live) == 0 {
		if len(gone) == 0 {
			return nil, "", nil
		}
		if n.Status == store.NodeStatusOnline {
			return nil, fmt.Sprintf("the server of provision %s is recorded as destroyed, but this node is still online", gone[0].ID), nil
		}
		srv := toRetireCloudServer(gone[0])
		srv.Gone = true
		return srv, "", nil
	}
	if len(live) > 1 {
		return nil, "more than one cloud server is recorded for this node", nil
	}
	p := live[0]
	problem := ""
	switch {
	case p.Elastic:
		problem = "it is a build runner, which the build worker removes itself"
	case p.ProviderServerID == "":
		problem = "no provider server id was recorded"
	case p.Status != store.NodeProvisionStatusReady && p.Status != store.NodeProvisionStatusDestroying:
		problem = "its status is " + p.Status
	case p.Name != n.Name || n.CreatedAt.Before(p.CreatedAt):
		problem = "its name or creation time does not fit this node"
	default:
		if problem, err = rt.agentAddressProblem(ctx, n.ID, p.IPAddress); err != nil {
			return nil, "", err
		}
	}
	if problem != "" {
		return nil, fmt.Sprintf("provision %s cannot be matched to this node with certainty: %s", p.ID, problem), nil
	}
	return toRetireCloudServer(p), "", nil
}

func toRetireCloudServer(p store.NodeProvision) *retireCloudServer {
	return &retireCloudServer{ProvisionID: p.ID, Provider: p.Provider, Region: p.Region, Name: p.Name, ServerID: p.ProviderServerID, IPAddress: p.IPAddress}
}

// agentAddressProblem compares where the agent last connected from with the server's recorded address.
func (rt *Router) agentAddressProblem(ctx context.Context, nodeID, want string) (string, error) {
	wantIP, err := netip.ParseAddr(want)
	if err != nil {
		return "no address was recorded for the cloud server", nil
	}
	ts, ok := rt.nodes.(nodeTrustStore)
	if !ok {
		return "the address its agent connects from is not recorded", nil
	}
	evs, err := ts.ListNodeSecurityEvents(ctx, nodeID, store.NodeSecurityFilter{Outcome: store.SecurityOutcomeAccepted, Limit: 50})
	if err != nil {
		return "", fmt.Errorf("list agent connections: %w", err)
	}
	var newest *store.NodeSecurityEvent
	for i := range evs {
		k := evs[i].Kind
		if (k == store.SecurityKindConnect || k == store.SecurityKindEnroll) && (newest == nil || evs[i].LastAt.After(newest.LastAt)) {
			newest = &evs[i]
		}
	}
	if newest == nil {
		return "the address its agent connects from is not recorded", nil
	}
	got, err := netip.ParseAddr(newest.SourceIP)
	if err != nil {
		return "the address its agent connects from is not recorded", nil
	}
	if got.Unmap() != wantIP.Unmap() {
		return fmt.Sprintf("its agent connects from %s, but the cloud server has the address %s", got.Unmap(), wantIP.Unmap()), nil
	}
	return "", nil
}

// refuseNodeRetire checks everything again right before the destroy, bound to the server the caller was shown.
// The provisioner it returns is the one that identified the server, and the only one that may delete it.
func (rt *Router) refuseNodeRetire(ctx context.Context, p store.NodeProvision, nodeID, serverID string) (NodeProvisioner, *provisionFailure) {
	conflict := func(msg string) (NodeProvisioner, *provisionFailure) {
		return nil, provisionRefused(http.StatusConflict, "nothing was destroyed: "+msg)
	}
	if rt.isLocalNode(nodeID) || nodeID == localNodeLabel {
		return conflict("this is the control plane's own server")
	}
	if p.NodeID != nodeID || serverID == "" || p.ProviderServerID != serverID {
		return conflict("the cloud server is not the one that was shown")
	}
	n, err := rt.nodes.GetNode(ctx, nodeID)
	if errors.Is(err, store.ErrNodeNotFound) {
		return conflict("the node no longer exists")
	}
	if err != nil {
		return nil, provisionInternal("api: node retire: load node failed", err)
	}
	if n.Schedulable {
		return conflict("the node is open for new apps again, drain it first")
	}
	// The provider can be slow, so it is asked before the look at what is on the server, not after.
	provisioner, problem := rt.confirmServerAtProvider(ctx, p)
	if problem != "" {
		return conflict(problem)
	}
	check, err := rt.checkNodeRetire(ctx, n)
	if err != nil {
		return nil, provisionInternal("api: node retire: check failed", err)
	}
	if why := check.blocker(); why != "" {
		return conflict(why)
	}
	if s := check.CloudServer; s.Gone || s.ProvisionID != p.ID || s.ServerID != serverID || s.IPAddress != p.IPAddress {
		return conflict("the cloud server is not the one that was shown")
	}
	return provisioner, nil
}

// confirmServerAtProvider asks the provider for the recorded id and wants the recorded address back.
// Not found is a refusal too: with a credential of another account, a live server looks gone.
func (rt *Router) confirmServerAtProvider(ctx context.Context, p store.NodeProvision) (NodeProvisioner, string) {
	provisioner, problem := rt.retireProvisioner(ctx, p)
	if problem != "" {
		return nil, problem
	}
	_, ip, err := provisioner.GetServer(ctx, p.ProviderServerID)
	if err != nil {
		// The provider error can echo request detail, so only its status code is logged.
		rt.logger.Error("api: node retire: provider lookup failed", slog.String("provision_id", p.ID), slog.String("provider", p.Provider), slog.Int("provider_status", providerErrorStatus(err)))
		return nil, fmt.Sprintf("%s did not confirm server %s. Check the credential and the provider console", p.Provider, p.ProviderServerID)
	}
	got, gerr := netip.ParseAddr(ip)
	want, werr := netip.ParseAddr(p.IPAddress)
	if gerr != nil || werr != nil || got.Unmap() != want.Unmap() {
		return nil, fmt.Sprintf("%s does not report the recorded address for server %s, so it may be another server", p.Provider, p.ProviderServerID)
	}
	return provisioner, ""
}

// retireProvisioner resolves the account that built the server and holds one credential for its lifetime.
// A plugin provisioner reads the stored credential on every call, so here it gets a copy read once.
func (rt *Router) retireProvisioner(ctx context.Context, p store.NodeProvision) (NodeProvisioner, string) {
	provisioner, ok, _, msg := rt.resolveProvisionerForRow(ctx, p)
	if !ok {
		return nil, msg
	}
	if isKnownNodeProvider(p.Provider) {
		return provisioner, ""
	}
	cred, err := rt.pluginCredentialSource()(ctx, p.Provider)
	if err != nil {
		return nil, "the provider credential could not be read"
	}
	pinned, perr := rt.resolvePluginProvisioner(ctx, p.Provider, candidateCredentialSource(string(cred)))
	if perr != nil {
		return nil, perr.Msg
	}
	return pinned, ""
}
