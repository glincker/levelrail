package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type k8sNodeRow struct {
	Name    string   `json:"name"`
	Ready   bool     `json:"ready"`
	Roles   []string `json:"roles"`
	Kubelet string   `json:"kubelet_version"`
}

type k8sNamespaceRow struct {
	Name  string `json:"name"`
	Phase string `json:"phase"`
}

// k8sReadClient resolves the named cluster to a client, or writes the refusal.
func (rt *Router) k8sReadClient(w http.ResponseWriter, r *http.Request) (*k8sconn.Client, bool) {
	if !rt.k8sGate(w, r) {
		return nil, false
	}
	c, err := rt.k8sClusterRows.GetK8sCluster(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrK8sClusterNotFound) {
		writeError(w, http.StatusNotFound, "cluster not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: get k8s cluster failed", err)
		return nil, false
	}
	cl, err := rt.loadK8sClient(r.Context(), c)
	if err != nil {
		writeK8sLoadError(w, err)
		return nil, false
	}
	return cl, true
}

// writeK8sCallError maps a cluster call failure to a status without echoing the server body.
// need names the permission the call required, empty when it is not a cluster-scope read.
func writeK8sCallError(w http.ResponseWriter, err error, need string) {
	writeK8sCallErrorFix(w, err, need, "the read-only ClusterRole from clusters rbac --cluster-read")
}

// writeK8sCallErrorFix is writeK8sCallError with the role that grants need named by the caller.
func writeK8sCallErrorFix(w http.ResponseWriter, err error, need, fix string) {
	switch classifyK8sError(err) {
	case "unauthorized", "forbidden":
		if need != "" {
			writeError(w, http.StatusBadGateway, "the cluster refused the stored credential: it lacks the cluster-scope permission "+need+"; the namespaced role from clusters rbac does not grant it, add "+fix)
			return
		}
		writeError(w, http.StatusBadGateway, "the cluster refused the stored credential for this read")
	default:
		writeError(w, http.StatusBadGateway, "the cluster did not answer the request")
	}
}

func (rt *Router) handleListK8sNodes(w http.ResponseWriter, r *http.Request) {
	cl, ok := rt.k8sReadClient(w, r)
	if !ok {
		return
	}
	nodes, err := cl.ListNodes(r.Context())
	if err != nil {
		writeK8sCallError(w, err, "list nodes")
		return
	}
	out := make([]k8sNodeRow, 0, len(nodes))
	for _, n := range nodes {
		roles := n.Roles
		if roles == nil {
			roles = []string{}
		}
		out = append(out, k8sNodeRow{Name: n.Name, Ready: n.Ready, Roles: roles, Kubelet: n.Kubelet})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": out})
}

// k8sHealth is the one-glance cluster summary. Node fields are omitted when the credential cannot list nodes.
type k8sHealth struct {
	ServerVersion string  `json:"server_version"`
	NodeCount     int     `json:"node_count"`
	NodesReady    int     `json:"nodes_ready"`
	ReadyRatio    float64 `json:"ready_ratio"`
	Healthy       bool    `json:"healthy"`
	// Agent cluster fields; absent for a direct cluster.
	AgentConnected *bool      `json:"agent_connected,omitempty"`
	AgentVersion   string     `json:"agent_version,omitempty"`
	AgentLastSeen  *time.Time `json:"agent_last_seen,omitempty"`
	RelayClass     string     `json:"relay_class,omitempty"`
}

func (rt *Router) handleGetK8sClusterHealth(w http.ResponseWriter, r *http.Request) {
	if !rt.k8sGate(w, r) {
		return
	}
	c, err := rt.k8sClusterRows.GetK8sCluster(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrK8sClusterNotFound) {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get k8s cluster failed", err)
		return
	}
	if c.Kind == store.K8sClusterKindAgent {
		rt.writeK8sAgentHealth(w, r, c)
		return
	}
	cl, err := rt.loadK8sClient(r.Context(), c)
	if err != nil {
		writeK8sLoadError(w, err)
		return
	}
	ver, err := cl.ServerVersion(r.Context())
	if err != nil {
		writeK8sCallError(w, err, "")
		return
	}
	nodes, err := cl.ListNodes(r.Context())
	if err != nil {
		writeK8sCallError(w, err, "list nodes")
		return
	}
	h := k8sHealth{ServerVersion: ver, NodeCount: len(nodes)}
	for _, n := range nodes {
		if n.Ready {
			h.NodesReady++
		}
	}
	if h.NodeCount > 0 {
		h.ReadyRatio = float64(h.NodesReady) / float64(h.NodeCount)
	}
	h.Healthy = h.NodeCount > 0 && h.NodesReady == h.NodeCount
	writeJSON(w, http.StatusOK, h)
}

func (rt *Router) handleListK8sNamespaces(w http.ResponseWriter, r *http.Request) {
	cl, ok := rt.k8sReadClient(w, r)
	if !ok {
		return
	}
	list, err := cl.ListNamespaces(r.Context())
	if err != nil {
		writeK8sCallError(w, err, "list namespaces")
		return
	}
	out := make([]k8sNamespaceRow, 0, len(list))
	for _, n := range list {
		out = append(out, k8sNamespaceRow{Name: n.Name, Phase: n.Phase})
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespaces": out})
}

type k8sWorkloadRow struct {
	Name            string `json:"name"`
	Namespace       string `json:"namespace"`
	Image           string `json:"image"`
	ExtraContainers int    `json:"extra_containers"`
	ReadyReplicas   int    `json:"ready_replicas"`
	DesiredReplicas int    `json:"desired_replicas"`
}

// handleListK8sWorkloads lists Deployments Levelrail did not create, one page at a time.
func (rt *Router) handleListK8sWorkloads(w http.ResponseWriter, r *http.Request) {
	cl, ok := rt.k8sReadClient(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	maxLimit := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyK8sWorkloadsPageSize)
	limit := maxLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, maxLimit)
	}
	page, err := cl.ListUnmanagedWorkloads(r.Context(), q.Get("namespace"), limit, q.Get("continue"))
	if errors.Is(err, k8sconn.ErrInvalidNamespace) {
		writeError(w, http.StatusBadRequest, "namespace must be a lowercase DNS label")
		return
	}
	if err != nil {
		// Deployments are an opt-in role of their own: their specs can carry env values.
		writeK8sCallErrorFix(w, err, "list deployments", "the read-only workloads ClusterRole from clusters rbac --workloads")
		return
	}
	out := make([]k8sWorkloadRow, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, k8sWorkloadRow{Name: it.Name, Namespace: it.Namespace, Image: it.Image,
			ExtraContainers: it.ExtraContainers, ReadyReplicas: it.ReadyReplicas, DesiredReplicas: it.DesiredReplicas})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workloads": out, "truncated": page.Continue != "", "continue": page.Continue})
}
