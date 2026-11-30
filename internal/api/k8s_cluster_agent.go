package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/k8srelay"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// K8sRelayOpener is the part of the agent server the relay needs: open one tunnel to a node.
type K8sRelayOpener interface {
	OpenK8sTunnel(ctx context.Context, nodeID string) (*agent.TunnelConn, error)
	NodeConnected(nodeID string) bool
	NodeCapabilities(nodeID string) []string
}

// WithK8sRelay lets agent clusters reach their API server through the connected cluster agent.
func WithK8sRelay(o K8sRelayOpener) Option {
	return func(rt *Router) { rt.k8sRelay = o }
}

const k8sAgentServerPrefix = "agent://"

var (
	errK8sAgentOffline = errors.New("the cluster agent is not connected")
	errK8sAgentPending = errors.New("the cluster agent has not enrolled yet; apply the install manifest")
)

// relayConn adapts a tunnel to net.Conn. The client's request timeout closes the tunnel,
// so deadlines on the conn itself are not needed.
type relayConn struct{ *agent.TunnelConn }

type relayAddr struct{}

func (relayAddr) Network() string { return "k8s-relay" }
func (relayAddr) String() string  { return "k8s-relay" }

func (relayConn) LocalAddr() net.Addr              { return relayAddr{} }
func (relayConn) RemoteAddr() net.Addr             { return relayAddr{} }
func (relayConn) SetDeadline(time.Time) error      { return nil }
func (relayConn) SetReadDeadline(time.Time) error  { return nil }
func (relayConn) SetWriteDeadline(time.Time) error { return nil }

// k8sRelayDial opens tunnels only to the node stored on the cluster row; no request value can name another.
func k8sRelayDial(o K8sRelayOpener, nodeID string) func(ctx context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		switch {
		case nodeID == "":
			return nil, errK8sAgentPending
		case o == nil || !o.NodeConnected(nodeID):
			return nil, errK8sAgentOffline
		}
		tc, err := o.OpenK8sTunnel(ctx, nodeID)
		if err != nil {
			return nil, err
		}
		return relayConn{tc}, nil
	}
}

// newK8sRelayClient builds the client of an agent cluster: no egress guard and no credential,
// because the agent in the cluster holds the only one.
func (rt *Router) newK8sRelayClient(ctx context.Context, c store.K8sCluster) (*k8sconn.Client, error) {
	if c.Kind != store.K8sClusterKindAgent || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sClusterAgentOn) {
		return nil, errK8sAgentOff
	}
	lim := k8sconn.LoadLimits(ctx, rt.runtimeSettings)
	return k8sconn.NewClient(ctx, k8sconn.Config{Timeout: lim.Timeout, MaxBody: lim.MaxBody, RelayDial: k8sRelayDial(rt.k8sRelay, c.AgentNodeID)})
}

var errK8sAgentOff = errors.New("agent clusters are off; enable the runtime setting k8s.cluster_agent_enabled")

// k8sAgentHealth is the relay state shown beside the cluster health.
type k8sAgentHealth struct {
	Connected bool
	Version   string
	LastSeen  *time.Time
}

func (rt *Router) k8sAgentState(ctx context.Context, c store.K8sCluster) k8sAgentHealth {
	h := k8sAgentHealth{}
	if c.AgentNodeID == "" {
		return h
	}
	h.Connected = rt.k8sRelay != nil && rt.k8sRelay.NodeConnected(c.AgentNodeID)
	if n, err := rt.nodes.GetNode(ctx, c.AgentNodeID); err == nil && n != nil {
		h.Version, h.LastSeen = n.AgentVersion, n.LastSeenAt
	}
	return h
}

// k8sRelayClass reduces a relay failure to one stable word.
func k8sRelayClass(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, errK8sAgentPending):
		return "pending"
	case errors.Is(err, errK8sAgentOffline), errors.Is(err, agent.ErrNodeOffline):
		return "agent_offline"
	case errors.Is(err, agent.ErrAgentLacksCapability), errors.Is(err, agent.ErrTunnelUnsupported):
		return "agent_unsupported"
	}
	return classifyK8sError(err)
}

// k8sAgentConnectResponse is the cluster row plus the one-time manifest. The manifest holds the
// join token, so it is returned once and never stored or audited.
type k8sAgentConnectResponse struct {
	k8sClusterResource
	Manifest           string    `json:"manifest"`
	JoinTokenExpiresAt time.Time `json:"join_token_expires_at"`
}

type k8sAgentJoinCluster interface {
	SetNodeJoinTokenCluster(ctx context.Context, tokenID, cluster string) error
}

// connectK8sAgentCluster creates a pending agent cluster and prints the install manifest. Nothing is applied to the cluster.
func (rt *Router) connectK8sAgentCluster(w http.ResponseWriter, r *http.Request, req k8sConnectRequest) {
	ctx := r.Context()
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sClusterAgentOn) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sAgentDisabled, errK8sAgentOff.Error())
		return
	}
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	if frozen, reason := rt.freezeStatus(ctx, ""); frozen {
		writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, "changes are frozen: "+reason)
		return
	}
	image := rt.runtimeSettings.String(ctx, runtimesettings.KeyK8sClusterAgentImage)
	if image == "" {
		writeCodedError(w, http.StatusConflict, errCodeK8sAgentImageUnset, "no cluster agent image is configured; a root user must set the runtime setting k8s.cluster_agent_image to a digest pinned image reference first")
		return
	}
	joiner, ok := rt.nodes.(k8sAgentJoinCluster)
	if !ok {
		writeError(w, http.StatusNotImplemented, "agent clusters are not available on this store")
		return
	}
	if req.Kubeconfig != "" || req.Server != "" || req.Token != "" || req.CA != "" || req.Auth != "" || req.EKS != nil || req.GKE != nil || req.AKS != nil {
		writeError(w, http.StatusBadRequest, "an agent cluster takes no kubeconfig, server or credential; the agent in the cluster holds them")
		return
	}
	addr := req.ControlPlaneAddr
	if addr == "" {
		addr = rt.defaultControlPlaneAddr()
	}
	if !controlPlaneAddrRe.MatchString(addr) {
		writeError(w, http.StatusBadRequest, "control_plane_addr must be host:port, the address the agent in the cluster dials")
		return
	}
	namespaces := req.Namespaces
	if len(namespaces) == 0 {
		namespaces = []string{rt.runtimeSettings.String(ctx, runtimesettings.KeyK8sDefaultNamespace)}
	}
	cfg := k8srelay.Config{Namespaces: namespaces, ClusterRead: req.ClusterRead, Writes: req.Writes}
	// Validate before any row exists, so a bad request leaves nothing behind.
	if err := (k8srelay.ManifestInput{Cluster: req.Name, Image: image, ControlPlaneAddr: addr, JoinToken: "validate", Config: cfg}).Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, actor, _, _ := rt.callerPrincipal(r)
	row := store.K8sCluster{Name: req.Name, Server: k8sAgentServerPrefix + req.Name, AuthMode: "agent", CreatedBy: actor, Kind: store.K8sClusterKindAgent}
	if err := rt.k8sClusterRows.CreateK8sCluster(ctx, row); err != nil {
		if errors.Is(err, store.ErrK8sClusterExists) {
			rt.k8sConnectFailed(w, r, http.StatusConflict, row, "a cluster with this name already exists")
			return
		}
		rt.internalError(w, "api: create k8s agent cluster failed", err)
		return
	}
	bg := context.WithoutCancel(ctx)
	tok, err := rt.mintNodeJoinToken(ctx, rt.joinTokenTTLFor(ctx, false))
	if err == nil {
		err = joiner.SetNodeJoinTokenCluster(ctx, tok.id, req.Name)
	}
	var manifest string
	if err == nil {
		manifest, err = k8srelay.RenderManifest(k8srelay.ManifestInput{
			Cluster: req.Name, Image: image, ControlPlaneAddr: addr, CAFingerprint: rt.agentCAFingerprint, JoinToken: tok.plaintext, Config: cfg,
		})
	}
	if err != nil {
		rt.rollbackK8sConnect(bg, req.Name)
		rt.internalError(w, "api: prepare k8s agent manifest failed", err)
		return
	}
	rt.auditK8sCluster(r, auditK8sClusterConnected, row, http.StatusCreated)
	created, gerr := rt.k8sClusterRows.GetK8sCluster(ctx, req.Name)
	if gerr != nil {
		created = row
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, k8sAgentConnectResponse{k8sClusterResource: toK8sClusterResource(created), Manifest: manifest, JoinTokenExpiresAt: tok.expiresAt})
}

// writeK8sAgentHealth answers 200 even when the agent is away, so the state itself is visible.
func (rt *Router) writeK8sAgentHealth(w http.ResponseWriter, r *http.Request, c store.K8sCluster) {
	ctx := r.Context()
	st := rt.k8sAgentState(ctx, c)
	h := k8sHealth{AgentConnected: &st.Connected, AgentVersion: st.Version, AgentLastSeen: st.LastSeen}
	// The http client hides dial errors, so pending and offline are decided before any call.
	var err error
	switch {
	case c.AgentNodeID == "":
		err = errK8sAgentPending
	case !st.Connected:
		err = errK8sAgentOffline
	}
	if err == nil {
		var cl *k8sconn.Client
		if cl, err = rt.newK8sRelayClient(ctx, c); err == nil {
			h.ServerVersion, err = cl.ServerVersion(ctx)
		}
	}
	h.RelayClass = k8sRelayClass(err)
	if err == nil {
		cl, _ := rt.newK8sRelayClient(ctx, c)
		if nodes, nerr := cl.ListNodes(ctx); nerr == nil {
			h.NodeCount = len(nodes)
			for _, n := range nodes {
				if n.Ready {
					h.NodesReady++
				}
			}
			if h.NodeCount > 0 {
				h.ReadyRatio = float64(h.NodesReady) / float64(h.NodeCount)
			}
		}
		h.Healthy = st.Connected && (h.NodeCount == 0 || h.NodesReady == h.NodeCount)
	}
	_ = rt.k8sClusterRows.SetK8sClusterCheck(context.WithoutCancel(ctx), c.Name, h.RelayClass, time.Now())
	writeJSON(w, http.StatusOK, h)
}
