package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// K8sClusterResource is a connected cluster; the API never returns credentials.
type K8sClusterResource struct {
	Name           string     `json:"name"`
	Server         string     `json:"server"`
	AuthMode       string     `json:"auth_mode"`
	CAFingerprint  string     `json:"ca_fingerprint,omitempty"`
	Context        string     `json:"context,omitempty"`
	CreatedBy      string     `json:"created_by,omitempty"`
	CreatedAt      *time.Time `json:"created_at,omitempty"`
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	LastCheckClass string     `json:"last_check_class,omitempty"`
	Kind           string     `json:"kind,omitempty"`
	AgentNodeID    string     `json:"agent_node_id,omitempty"`
}

// K8sAgentConnectResult is the pending agent cluster and its one-time install manifest.
type K8sAgentConnectResult struct {
	K8sClusterResource
	Manifest           string    `json:"manifest"`
	JoinTokenExpiresAt time.Time `json:"join_token_expires_at"`
}

// ConnectK8sAgentCluster calls POST /api/v1/clusters with kind agent.
func (c *Client) ConnectK8sAgentCluster(ctx context.Context, req ConnectK8sClusterRequest) (K8sAgentConnectResult, error) {
	req.Kind = "agent"
	var out K8sAgentConnectResult
	err := c.do(ctx, http.MethodPost, "/api/v1/clusters", req, &out)
	return out, err
}

// ConnectK8sClusterRequest carries a kubeconfig, or a server with token and CA.
type ConnectK8sClusterRequest struct {
	Name       string `json:"name"`
	Kubeconfig string `json:"kubeconfig,omitempty"`
	Context    string `json:"context,omitempty"`
	Server     string `json:"server,omitempty"`
	Token      string `json:"token,omitempty"`
	CA         string `json:"ca,omitempty"`
	// AllowClusterAdmin accepts a cluster-admin credential when the server setting k8s.allow_cluster_admin is on.
	AllowClusterAdmin bool `json:"allow_cluster_admin,omitempty"`
	// Kind is remote (default) or local.
	Kind string `json:"kind,omitempty"`
	// Agent cluster scope.
	Namespaces       []string `json:"namespaces,omitempty"`
	ClusterRead      bool     `json:"cluster_read,omitempty"`
	Writes           bool     `json:"writes,omitempty"`
	ControlPlaneAddr string   `json:"control_plane_addr,omitempty"`
	// Auth is empty, aws_eks (EKS object below), gcp_gke (GKE object below) or azure_aks (AKS object below).
	Auth string               `json:"auth,omitempty"`
	EKS  *ConnectK8sEKSParams `json:"eks,omitempty"`
	// GKE is the service account key for auth gcp_gke; it is never returned.
	GKE *ConnectK8sGKEParams `json:"gke,omitempty"`
	// AKS is the Entra ID service principal for auth azure_aks; the secret is never returned.
	AKS *ConnectK8sAKSParams `json:"aks,omitempty"`
}

// ConnectK8sAKSParams carries the service principal the server seals.
type ConnectK8sAKSParams struct {
	TenantID     string `json:"tenant_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// ConnectK8sGKEParams carries the service account key file text the server seals.
type ConnectK8sGKEParams struct {
	ServiceAccountKey string `json:"service_account_key"`
}

// ConnectK8sEKSParams is an AWS identity the server seals; it is never returned.
type ConnectK8sEKSParams struct {
	Region          string `json:"region"`
	ClusterName     string `json:"cluster_name"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	SessionToken    string `json:"session_token,omitempty"`
}

// K8sClusterTestResult is the read-only connection check outcome.
type K8sClusterTestResult struct {
	OK           bool   `json:"ok"`
	Class        string `json:"class"`
	ClusterAdmin bool   `json:"cluster_admin,omitempty"`
}

// K8sNodeRow is one node as the control plane reports it.
type K8sNodeRow struct {
	Name    string   `json:"name"`
	Ready   bool     `json:"ready"`
	Roles   []string `json:"roles"`
	Kubelet string   `json:"kubelet_version"`
}

// K8sNamespaceRow is one namespace and its phase.
type K8sNamespaceRow struct {
	Name  string `json:"name"`
	Phase string `json:"phase"`
}

func k8sClusterPath(name string) string {
	return "/api/v1/clusters/" + PathEscape(name)
}

// ListK8sClusters calls GET /api/v1/clusters.
func (c *Client) ListK8sClusters(ctx context.Context) ([]K8sClusterResource, error) {
	var out struct {
		Clusters []K8sClusterResource `json:"clusters"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/clusters", nil, &out)
	return out.Clusters, err
}

// ConnectK8sCluster calls POST /api/v1/clusters.
func (c *Client) ConnectK8sCluster(ctx context.Context, req ConnectK8sClusterRequest) (K8sClusterResource, error) {
	var out K8sClusterResource
	err := c.do(ctx, http.MethodPost, "/api/v1/clusters", req, &out)
	return out, err
}

// GetK8sCluster calls GET /api/v1/clusters/{name}.
func (c *Client) GetK8sCluster(ctx context.Context, name string) (K8sClusterResource, error) {
	return getJSON[K8sClusterResource](ctx, c, k8sClusterPath(name))
}

// TestK8sCluster calls POST /api/v1/clusters/{name}/test.
func (c *Client) TestK8sCluster(ctx context.Context, name string) (K8sClusterTestResult, error) {
	var out K8sClusterTestResult
	err := c.do(ctx, http.MethodPost, k8sClusterPath(name)+"/test", nil, &out)
	return out, err
}

// ListK8sNodes calls GET /api/v1/clusters/{name}/nodes.
func (c *Client) ListK8sNodes(ctx context.Context, name string) ([]K8sNodeRow, error) {
	var out struct {
		Nodes []K8sNodeRow `json:"nodes"`
	}
	err := c.do(ctx, http.MethodGet, k8sClusterPath(name)+"/nodes", nil, &out)
	return out.Nodes, err
}

// K8sHealth is the cluster summary from GET /clusters/{name}/health.
type K8sHealth struct {
	ServerVersion string  `json:"server_version"`
	NodeCount     int     `json:"node_count"`
	NodesReady    int     `json:"nodes_ready"`
	ReadyRatio    float64 `json:"ready_ratio"`
	Healthy       bool    `json:"healthy"`
	// Agent cluster fields.
	AgentConnected *bool      `json:"agent_connected,omitempty"`
	AgentVersion   string     `json:"agent_version,omitempty"`
	AgentLastSeen  *time.Time `json:"agent_last_seen,omitempty"`
	RelayClass     string     `json:"relay_class,omitempty"`
}

// GetK8sClusterHealth calls GET /api/v1/clusters/{name}/health.
func (c *Client) GetK8sClusterHealth(ctx context.Context, name string) (K8sHealth, error) {
	return getJSON[K8sHealth](ctx, c, k8sClusterPath(name)+"/health")
}

// ListK8sNamespaces calls GET /api/v1/clusters/{name}/namespaces.
func (c *Client) ListK8sNamespaces(ctx context.Context, name string) ([]K8sNamespaceRow, error) {
	var out struct {
		Namespaces []K8sNamespaceRow `json:"namespaces"`
	}
	err := c.do(ctx, http.MethodGet, k8sClusterPath(name)+"/namespaces", nil, &out)
	return out.Namespaces, err
}

// DisconnectK8sCluster calls DELETE /api/v1/clusters/{name}.
func (c *Client) DisconnectK8sCluster(ctx context.Context, name string) error {
	return c.del(ctx, k8sClusterPath(name))
}

// K8sDeployRequest is the body of POST /clusters/{name}/deployments.
type K8sDeployRequest struct {
	App       string            `json:"app"`
	Namespace string            `json:"namespace,omitempty"`
	Image     string            `json:"image"`
	Port      int               `json:"port"`
	Replicas  *int              `json:"replicas,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Host      string            `json:"host,omitempty"`
	AllowRoot bool              `json:"allow_root,omitempty"`
	// PullSecret names a stored registry credential for a private image.
	PullSecret string `json:"pull_secret,omitempty"`
	// ReadinessPath adds an HTTP readiness probe; the cpu and memory fields override the server defaults within its caps.
	ReadinessPath string `json:"readiness_path,omitempty"`
	CPURequest    string `json:"cpu_request,omitempty"`
	CPULimit      string `json:"cpu_limit,omitempty"`
	MemoryRequest string `json:"memory_request,omitempty"`
	MemoryLimit   string `json:"memory_limit,omitempty"`
}

// K8sDeployResult lists the objects the deploy applied.
type K8sDeployResult struct {
	App       string   `json:"app"`
	Namespace string   `json:"namespace"`
	Objects   []string `json:"objects"`
	AllowRoot bool     `json:"allow_root"`
}

// K8sDeploymentRow is one recorded deployment; env values are never returned.
type K8sDeploymentRow struct {
	App       string     `json:"app"`
	Namespace string     `json:"namespace"`
	Image     string     `json:"image"`
	Port      int        `json:"port"`
	Replicas  int        `json:"replicas"`
	Host      string     `json:"host,omitempty"`
	AllowRoot bool       `json:"allow_root"`
	Objects   []string   `json:"objects"`
	CreatedBy string     `json:"created_by,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// K8sConditionRow is one workload condition.
type K8sConditionRow struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// K8sPodRow is one pod of the workload.
type K8sPodRow struct {
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// K8sDeploymentStatus is the live rollout state of one app.
type K8sDeploymentStatus struct {
	App            string            `json:"app"`
	Namespace      string            `json:"namespace"`
	Found          bool              `json:"found"`
	Ready          bool              `json:"ready"`
	Replicas       int               `json:"replicas"`
	ReadyReplicas  int               `json:"ready_replicas"`
	Updated        int               `json:"updated_replicas"`
	Conditions     []K8sConditionRow `json:"conditions"`
	Pods           []K8sPodRow       `json:"pods"`
	IngressAddress string            `json:"ingress_address,omitempty"`
	Reason         string            `json:"reason,omitempty"`
}

// DeployK8sApp calls POST /api/v1/clusters/{name}/deployments.
func (c *Client) DeployK8sApp(ctx context.Context, name string, req K8sDeployRequest) (K8sDeployResult, error) {
	var out K8sDeployResult
	err := c.do(ctx, http.MethodPost, k8sClusterPath(name)+"/deployments", req, &out)
	return out, err
}

// ListK8sDeployments calls GET /api/v1/clusters/{name}/deployments.
func (c *Client) ListK8sDeployments(ctx context.Context, name string) ([]K8sDeploymentRow, error) {
	var out struct {
		Deployments []K8sDeploymentRow `json:"deployments"`
	}
	err := c.do(ctx, http.MethodGet, k8sClusterPath(name)+"/deployments", nil, &out)
	return out.Deployments, err
}

// GetK8sDeploymentStatus calls GET /api/v1/clusters/{name}/deployments/{app}.
func (c *Client) GetK8sDeploymentStatus(ctx context.Context, name, app string) (K8sDeploymentStatus, error) {
	return getJSON[K8sDeploymentStatus](ctx, c, k8sClusterPath(name)+"/deployments/"+PathEscape(app))
}

// K8sWorkloadRow is one Deployment in the cluster that Levelrail did not create.
type K8sWorkloadRow struct {
	Name            string `json:"name"`
	Namespace       string `json:"namespace"`
	Image           string `json:"image"`
	ExtraContainers int    `json:"extra_containers"`
	ReadyReplicas   int    `json:"ready_replicas"`
	DesiredReplicas int    `json:"desired_replicas"`
}

// K8sWorkloadPage is one page from GET /clusters/{name}/workloads.
type K8sWorkloadPage struct {
	Workloads []K8sWorkloadRow `json:"workloads"`
	Truncated bool             `json:"truncated"`
	Continue  string           `json:"continue"`
}

// ListK8sWorkloads calls GET /api/v1/clusters/{name}/workloads.
func (c *Client) ListK8sWorkloads(ctx context.Context, name, namespace string, limit int, cont string) (K8sWorkloadPage, error) {
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if cont != "" {
		q.Set("continue", cont)
	}
	path := k8sClusterPath(name) + "/workloads"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[K8sWorkloadPage](ctx, c, path)
}
