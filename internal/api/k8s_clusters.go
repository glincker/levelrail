package api

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	secretsvc "github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// Audit actions for cluster changes. Rows carry names and hosts, never credentials.
const (
	auditK8sClusterConnected     = "k8s_cluster.connected"
	auditK8sClusterDisconnected  = "k8s_cluster.disconnected"
	auditK8sClusterTested        = "k8s_cluster.tested"
	auditK8sClusterConnectFailed = "k8s_cluster.connect_failed"
	// Recorded when an admin credential is connected through the explicit override.
	auditK8sClusterAdminOverride = "k8s_cluster.cluster_admin_override"
)

// Secret keys inside the per-cluster namespace.
const (
	k8sSecretToken      = "token"
	k8sSecretClientKey  = "client_key"
	k8sSecretClientCert = "client_cert"
	k8sSecretCA         = "ca"
	// EKS identity parts. All are stored sealed, region and cluster name included, so no column is needed.
	k8sSecretAWSKeyID   = "aws_key_id"
	k8sSecretAWSSecret  = "aws_secret"
	k8sSecretAWSSession = "aws_session"
	k8sSecretAWSRegion  = "aws_region"
	k8sSecretEKSCluster = "eks_cluster"
	// GKE identity: the minimal service account key file, sealed as one value.
	k8sSecretGCPKey = "gcp_sa_key" //nolint:gosec // a secret name, not a credential
	// AKS identity. Tenant and client id are not secret; only the client secret is masked.
	k8sSecretAzureTenant = "azure_tenant"
	k8sSecretAzureClient = "azure_client_id"
	k8sSecretAzureSecret = "azure_secret" //nolint:gosec // a secret name, not a credential
)

// k8sAuthEKS is the auth_mode of a cluster signed with an AWS access key.
const k8sAuthEKS = "aws_eks"

// k8sAuthGKE is the auth_mode of a cluster signed with a Google service account key.
const k8sAuthGKE = "gcp_gke"

// k8sAuthAKS is the auth_mode of a cluster minted from an Entra ID service principal.
const k8sAuthAKS = "azure_aks"

var (
	errK8sEKSOff = errors.New("amazon eks clusters are off; enable the runtime setting k8s.eks_enabled")
	errK8sGKEOff = errors.New("google gke clusters are off; enable the runtime setting k8s.gke_enabled")
	errK8sAKSOff = errors.New("azure aks clusters are off; enable the runtime setting k8s.aks_enabled")
)

// writeK8sLoadError gives a switched-off EKS feature its stable code and keeps the rest generic.
func writeK8sLoadError(w http.ResponseWriter, err error) {
	if errors.Is(err, errK8sEKSOff) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sEKSDisabled, errK8sEKSOff.Error())
		return
	}
	if errors.Is(err, errK8sGKEOff) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sGKEDisabled, errK8sGKEOff.Error())
		return
	}
	if errors.Is(err, errK8sAKSOff) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sAKSDisabled, errK8sAKSOff.Error())
		return
	}
	writeError(w, http.StatusBadGateway, "cluster is unreachable or its credentials cannot be loaded")
}

const k8sEKSHostMessage = "the server host must end in eks.amazonaws.com or eks.amazonaws.com.cn; the runtime setting k8s.eks_any_server_host lifts this"

const k8sAKSHostMessage = "the server host must end in azmk8s.io, azmk8s.us or chinacloudapi.cn; the runtime setting k8s.aks_any_server_host lifts this"

const k8sGKEHostMessage = "the server host must end in gke.goog or be an IP address; the runtime setting k8s.gke_any_server_host lifts this"

var k8sClusterNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// K8sClusterRows is the store surface the cluster routes need.
type K8sClusterRows interface {
	ListK8sClusters(ctx context.Context) ([]store.K8sCluster, error)
	GetK8sCluster(ctx context.Context, name string) (store.K8sCluster, error)
	CreateK8sCluster(ctx context.Context, c store.K8sCluster) error
	SetK8sClusterCheck(ctx context.Context, name, class string, at time.Time) error
	DeleteK8sCluster(ctx context.Context, name string) error
}

func k8sClusterStoreOf(s Store) K8sClusterRows {
	r, _ := s.(K8sClusterRows)
	return r
}

// k8sClusterSecrets is what the cluster routes need beyond NodeProviderSecrets.
type k8sClusterSecrets interface {
	NodeProviderSecrets
	DeleteAll(ctx context.Context, serviceName string) error
}

// k8sClusterResource never carries credential material.
type k8sClusterResource struct {
	Name           string     `json:"name"`
	Server         string     `json:"server"`
	AuthMode       string     `json:"auth_mode"`
	CAFingerprint  string     `json:"ca_fingerprint,omitempty"`
	Context        string     `json:"context,omitempty"`
	CreatedBy      string     `json:"created_by,omitempty"`
	CreatedAt      *time.Time `json:"created_at,omitempty"`
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	LastCheckClass string     `json:"last_check_class,omitempty"`
	Kind           string     `json:"kind"`
	AgentNodeID    string     `json:"agent_node_id,omitempty"`
}

type k8sClusterListResponse struct {
	Clusters []k8sClusterResource `json:"clusters"`
}

// k8sConnectRequest takes a kubeconfig, or a server with a service-account token and CA.
type k8sConnectRequest struct {
	Name       string `json:"name"`
	Kubeconfig string `json:"kubeconfig,omitempty"`
	Context    string `json:"context,omitempty"`
	Server     string `json:"server,omitempty"`
	Token      string `json:"token,omitempty"`
	CA         string `json:"ca,omitempty"`
	// AllowClusterAdmin accepts a cluster-admin credential, and only works while k8s.allow_cluster_admin is on.
	AllowClusterAdmin bool `json:"allow_cluster_admin,omitempty"`
	// Kind is remote (default), local or agent.
	Kind string `json:"kind,omitempty"`
	// Agent cluster scope: target namespaces, optional cluster-wide reads, and whether the agent may write.
	Namespaces       []string `json:"namespaces,omitempty"`
	ClusterRead      bool     `json:"cluster_read,omitempty"`
	Writes           bool     `json:"writes,omitempty"`
	ControlPlaneAddr string   `json:"control_plane_addr,omitempty"`
	// Auth is empty (kubeconfig or token) or aws_eks, which needs the eks object and a server and ca.
	Auth string         `json:"auth,omitempty"`
	EKS  *k8sEKSRequest `json:"eks,omitempty"`
	// GKE is the service account key for auth gcp_gke.
	GKE *k8sGKERequest `json:"gke,omitempty"`
	// AKS is the Entra ID service principal for auth azure_aks.
	AKS *k8sAKSRequest `json:"aks,omitempty"`
}

// k8sAKSRequest is a service principal that is stored sealed and never returned.
type k8sAKSRequest struct {
	TenantID     string `json:"tenant_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// k8sGKERequest carries the service account key file as text; it is stored sealed and never returned.
type k8sGKERequest struct {
	ServiceAccountKey string `json:"service_account_key"`
}

// k8sEKSRequest is an AWS identity that is stored sealed and never returned.
type k8sEKSRequest struct {
	Region          string `json:"region"`
	ClusterName     string `json:"cluster_name"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	SessionToken    string `json:"session_token,omitempty"`
}

type k8sTestResponse struct {
	OK           bool   `json:"ok"`
	Class        string `json:"class"`
	ClusterAdmin bool   `json:"cluster_admin,omitempty"`
}

func toK8sClusterResource(c store.K8sCluster) k8sClusterResource {
	res := k8sClusterResource{
		Name: c.Name, Server: c.Server, AuthMode: c.AuthMode, CAFingerprint: c.CAFingerprint,
		Context: c.ContextName, CreatedBy: c.CreatedBy, LastCheckClass: c.LastCheckClass, Kind: c.Kind, AgentNodeID: c.AgentNodeID,
	}
	if !c.CreatedAt.IsZero() {
		t := c.CreatedAt
		res.CreatedAt = &t
	}
	if !c.LastCheckedAt.IsZero() {
		t := c.LastCheckedAt
		res.LastCheckedAt = &t
	}
	return res
}

// k8sGate writes the refusal and returns false while the feature is off or the store is missing.
func (rt *Router) k8sGate(w http.ResponseWriter, r *http.Request) bool {
	if rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyK8sClustersEnabled) {
		writeError(w, http.StatusForbidden, "kubernetes clusters are off; enable the runtime setting k8s.clusters_enabled")
		return false
	}
	if rt.k8sClusterRows == nil {
		writeError(w, http.StatusNotImplemented, "kubernetes clusters are not available on this store")
		return false
	}
	return true
}

// k8sSecretsUnavailableMessage tells a malformed APP_MASTER_KEY apart from a missing key
// without echoing the value: boot leaves the secrets store unset in both cases.
func k8sSecretsUnavailableMessage(envKeySet bool) string {
	if envKeySet {
		return "storing cluster credentials needs the secrets master key, but APP_MASTER_KEY is set and malformed; fix it or unset it to use the key file"
	}
	return "storing cluster credentials needs the secrets master key"
}

func (rt *Router) k8sSecrets() (k8sClusterSecrets, bool) {
	s, ok := rt.nodeProviderSecrets.(k8sClusterSecrets)
	return s, ok && s != nil
}

// k8sGuard allows private and loopback API servers for local rows or through the runtime setting.
// Metadata and link-local addresses stay refused either way.
func (rt *Router) k8sGuard(ctx context.Context, kind string) trafficpolicy.EgressGuard {
	return k8sconn.GuardFor(kind == store.K8sClusterKindLocal, k8sconn.AllowPrivateAPI(ctx, rt.runtimeSettings))
}

func (rt *Router) newK8sClient(ctx context.Context, kind string, creds k8sconn.Credentials) (*k8sconn.Client, error) {
	lim := k8sconn.LoadLimits(ctx, rt.runtimeSettings)
	return k8sconn.NewClient(ctx, k8sconn.Config{Creds: creds, Guard: rt.k8sGuard(ctx, kind), Timeout: lim.Timeout, MaxBody: lim.MaxBody})
}

func (rt *Router) handleListK8sClusters(w http.ResponseWriter, r *http.Request) {
	if !rt.k8sGate(w, r) {
		return
	}
	list, err := rt.k8sClusterRows.ListK8sClusters(r.Context())
	if err != nil {
		rt.internalError(w, "api: list k8s clusters failed", err)
		return
	}
	out := k8sClusterListResponse{Clusters: make([]k8sClusterResource, 0, len(list))}
	for _, c := range list {
		out.Clusters = append(out.Clusters, toK8sClusterResource(c))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleGetK8sCluster(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, toK8sClusterResource(c))
}

func (rt *Router) handleConnectK8sCluster(w http.ResponseWriter, r *http.Request) {
	if !rt.k8sGate(w, r) {
		return
	}
	ctx := r.Context()
	lim := k8sconn.LoadLimits(ctx, rt.runtimeSettings)
	// JSON escaping can multiply a document, so the body cap is looser than the document cap.
	var req k8sConnectRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, int64(lim.KubeconfigMax)*4+4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !k8sClusterNameRe.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must be lowercase letters, digits and dashes, up to 63 characters")
		return
	}
	kind, err := k8sKindFromRequest(req.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if kind == store.K8sClusterKindAgent {
		rt.connectK8sAgentCluster(w, r, req)
		return
	}
	secrets, ok := rt.k8sSecrets()
	if !ok {
		writeError(w, http.StatusNotImplemented, k8sSecretsUnavailableMessage(os.Getenv("APP_MASTER_KEY") != ""))
		return
	}
	if kind == store.K8sClusterKindLocal && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sLocalClustersOn) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sLocalDisabled, "local clusters are off; enable the runtime setting k8s.local_clusters_enabled to connect kind local")
		return
	}
	if req.Auth == k8sAuthEKS && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sEKSEnabled) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sEKSDisabled, "amazon eks clusters are off; enable the runtime setting k8s.eks_enabled")
		return
	}
	if req.Auth == k8sAuthGKE && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sGKEEnabled) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sGKEDisabled, errK8sGKEOff.Error())
		return
	}
	if req.Auth == k8sAuthAKS && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAKSEnabled) {
		writeCodedError(w, http.StatusForbidden, errCodeK8sAKSDisabled, errK8sAKSOff.Error())
		return
	}
	if (req.Auth == k8sAuthEKS || req.Auth == k8sAuthGKE || req.Auth == k8sAuthAKS) && kind != store.K8sClusterKindRemote {
		writeError(w, http.StatusBadRequest, "an eks, gke or aks cluster must be kind remote")
		return
	}
	creds, err := k8sCredsFromRequest(req, lim.KubeconfigMax)
	if err != nil {
		rt.k8sConnectFailed(w, r, http.StatusBadRequest, store.K8sCluster{Name: req.Name}, err.Error())
		return
	}
	if creds.EKS != nil && !k8sconn.EKSHostAllowed(creds.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sEKSAnyHost) {
		rt.k8sConnectFailed(w, r, http.StatusBadRequest, store.K8sCluster{Name: req.Name}, k8sEKSHostMessage)
		return
	}
	if creds.GKE != nil && !k8sconn.GKEHostAllowed(creds.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sGKEAnyHost) {
		rt.k8sConnectFailed(w, r, http.StatusBadRequest, store.K8sCluster{Name: req.Name}, k8sGKEHostMessage)
		return
	}
	if creds.AKS != nil && !k8sconn.AKSHostAllowed(creds.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAKSAnyHost) {
		rt.k8sConnectFailed(w, r, http.StatusBadRequest, store.K8sCluster{Name: req.Name}, k8sAKSHostMessage)
		return
	}
	// From here the server URL is validated and carries no credentials, so it is safe to audit.
	failed := store.K8sCluster{Name: req.Name, Server: creds.Server, Kind: kind}
	// Building the client runs the SSRF check once, so a refused address never gets stored.
	client, err := rt.newK8sClient(ctx, kind, creds)
	if err != nil {
		msg := "api server address refused or unusable"
		if errors.Is(err, trafficpolicy.ErrBlockedTarget) {
			msg = "api server address refused: private and loopback addresses need kind local or the runtime setting k8s.allow_private_api, metadata and link-local addresses are always refused"
		}
		rt.k8sConnectFailed(w, r, http.StatusBadRequest, failed, msg)
		return
	}
	// Fail closed: a review that errors or is incomplete counts as unverified and needs the same override.
	adminOverride := false
	admin, aerr := client.CredentialIsClusterAdmin(ctx)
	if aerr != nil || admin {
		refusal := k8sconn.ClusterAdminRefusal
		if aerr != nil {
			refusal = k8sconn.ErrAdminCheckUnverified.Error() + "; to connect anyway, set allow_cluster_admin on the request (--allow-cluster-admin) and turn on the runtime setting k8s.allow_cluster_admin"
		}
		if !req.AllowClusterAdmin {
			rt.k8sConnectFailed(w, r, http.StatusConflict, failed, refusal)
			return
		}
		if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAllowClusterAdmin) {
			rt.k8sConnectFailed(w, r, http.StatusConflict, failed, "allow_cluster_admin needs the runtime setting k8s.allow_cluster_admin turned on first; "+refusal)
			return
		}
		adminOverride = true
	}
	_, actor, _, _ := rt.callerPrincipal(r)
	row := store.K8sCluster{
		Name: req.Name, Server: creds.Server, ServerName: creds.ServerName, AuthMode: k8sAuthMode(creds),
		CAFingerprint: caFingerprint(creds.CA), ContextName: req.Context, CreatedBy: actor, Kind: kind,
	}
	// The row goes in first: its primary key picks one winner, and a loser must never touch the
	// winner's secrets, so the conflict path deletes nothing.
	if err := rt.k8sClusterRows.CreateK8sCluster(ctx, row); err != nil {
		if errors.Is(err, store.ErrK8sClusterExists) {
			rt.k8sConnectFailed(w, r, http.StatusConflict, failed, "a cluster with this name already exists")
			return
		}
		rt.internalError(w, "api: create k8s cluster failed", err)
		rt.auditK8sCluster(r, auditK8sClusterConnectFailed, failed, http.StatusInternalServerError)
		return
	}
	bg := context.WithoutCancel(ctx)
	ns := store.K8sClusterSecretsKey(req.Name)
	// Clear anything a past cluster of this name left behind before writing our own.
	err = secrets.DeleteAll(ctx, ns)
	if err == nil {
		err = secrets.DeleteAll(ctx, k8sPullNamespace(req.Name))
	}
	if err != nil {
		rt.rollbackK8sConnect(bg, req.Name)
		rt.internalError(w, "api: clear k8s credentials failed", err)
		rt.auditK8sCluster(r, auditK8sClusterConnectFailed, failed, http.StatusInternalServerError)
		return
	}
	for key, val := range k8sSecretValues(creds) {
		if val == "" {
			continue
		}
		if err := secrets.SetValue(ctx, ns, key, val); err != nil {
			_ = secrets.DeleteAll(bg, ns)
			rt.rollbackK8sConnect(bg, req.Name)
			rt.internalError(w, "api: store k8s credential failed", err)
			rt.auditK8sCluster(r, auditK8sClusterConnectFailed, failed, http.StatusInternalServerError)
			return
		}
	}
	if adminOverride {
		rt.auditK8sCluster(r, auditK8sClusterAdminOverride, row, http.StatusCreated)
	}
	rt.auditK8sCluster(r, auditK8sClusterConnected, row, http.StatusCreated)
	created, err := rt.k8sClusterRows.GetK8sCluster(ctx, req.Name)
	if err != nil {
		created = row
	}
	writeJSON(w, http.StatusCreated, toK8sClusterResource(created))
}

func k8sSecretValues(creds k8sconn.Credentials) map[string]string {
	m := map[string]string{
		k8sSecretToken: creds.Token, k8sSecretClientKey: string(creds.ClientKey),
		k8sSecretClientCert: string(creds.ClientCert), k8sSecretCA: string(creds.CA),
	}
	if e := creds.EKS; e != nil {
		m[k8sSecretAWSKeyID], m[k8sSecretAWSSecret], m[k8sSecretAWSSession] = e.KeyID, e.Secret, e.SessionToken
		m[k8sSecretAWSRegion], m[k8sSecretEKSCluster] = e.Region, e.ClusterName
	}
	if a := creds.AKS; a != nil {
		m[k8sSecretAzureTenant], m[k8sSecretAzureClient], m[k8sSecretAzureSecret] = a.TenantID, a.ClientID, a.Secret
	}
	if g := creds.GKE; g != nil {
		if kj, err := g.KeyJSON(); err == nil {
			m[k8sSecretGCPKey] = kj
		}
	}
	return m
}

func (rt *Router) rollbackK8sConnect(ctx context.Context, name string) {
	if err := rt.k8sClusterRows.DeleteK8sCluster(ctx, name); err != nil {
		rt.logger.Warn("api: roll back k8s cluster row failed", slog.String("cluster", name))
	}
}

// k8sConnectFailed audits the refused connect and answers with the same message.
func (rt *Router) k8sConnectFailed(w http.ResponseWriter, r *http.Request, status int, c store.K8sCluster, msg string) {
	rt.auditK8sCluster(r, auditK8sClusterConnectFailed, c, status)
	writeError(w, status, msg)
}

// k8sKindFromRequest defaults to remote; agent is gated by k8s.cluster_agent_enabled in its handler.
func k8sKindFromRequest(k string) (string, error) {
	switch k {
	case "", store.K8sClusterKindRemote:
		return store.K8sClusterKindRemote, nil
	case store.K8sClusterKindLocal:
		return k, nil
	case store.K8sClusterKindAgent:
		return k, nil
	}
	return "", errors.New("kind must be remote, local or agent")
}

// k8sCredsFromRequest parses the kubeconfig, or takes the direct server and token form.
func k8sCredsFromRequest(req k8sConnectRequest, maxBytes int) (k8sconn.Credentials, error) {
	if req.Auth == k8sAuthEKS {
		return k8sEKSCredsFromRequest(req)
	}
	if req.Auth == k8sAuthGKE {
		return k8sGKECredsFromRequest(req)
	}
	if req.Auth == k8sAuthAKS {
		return k8sAKSCredsFromRequest(req)
	}
	if req.Auth != "" || req.EKS != nil || req.GKE != nil || req.AKS != nil {
		return k8sconn.Credentials{}, errors.New("auth must be empty, aws_eks, gcp_gke or azure_aks")
	}
	if req.Kubeconfig != "" {
		return k8sconn.ParseKubeconfig([]byte(req.Kubeconfig), req.Context, maxBytes)
	}
	if req.Server == "" || req.Token == "" {
		return k8sconn.Credentials{}, errors.New("send a kubeconfig, or a server and a service account token")
	}
	if _, err := k8sconn.ParseServer(req.Server); err != nil {
		return k8sconn.Credentials{}, err
	}
	creds := k8sconn.Credentials{Server: req.Server, Token: req.Token}
	if req.CA != "" {
		creds.CA = []byte(req.CA)
		if !x509.NewCertPool().AppendCertsFromPEM(creds.CA) {
			return k8sconn.Credentials{}, errors.New("ca holds no pem certificate")
		}
	}
	return creds, nil
}

// k8sEKSCredsFromRequest needs a server and the cluster CA, since EKS uses a private CA.
func k8sEKSCredsFromRequest(req k8sConnectRequest) (k8sconn.Credentials, error) {
	if req.EKS == nil || req.Server == "" || req.CA == "" || req.Kubeconfig != "" || req.Token != "" {
		return k8sconn.Credentials{}, errors.New("an eks connect needs the eks object, a server and a ca, and no kubeconfig or token")
	}
	if _, err := k8sconn.ParseServer(req.Server); err != nil {
		return k8sconn.Credentials{}, err
	}
	if !x509.NewCertPool().AppendCertsFromPEM([]byte(req.CA)) {
		return k8sconn.Credentials{}, errors.New("ca holds no pem certificate")
	}
	e := k8sconn.EKSCredentials{
		Region: req.EKS.Region, ClusterName: req.EKS.ClusterName, KeyID: req.EKS.AccessKeyID,
		Secret: req.EKS.SecretAccessKey, SessionToken: req.EKS.SessionToken,
	}
	if err := e.Validate(); err != nil {
		return k8sconn.Credentials{}, err
	}
	secretmask.Add(e.Secret)
	secretmask.Add(e.SessionToken)
	return k8sconn.Credentials{Server: req.Server, CA: []byte(req.CA), EKS: &e}, nil
}

// k8sGKECredsFromRequest needs a server and the cluster CA, since GKE uses a private CA.
func k8sGKECredsFromRequest(req k8sConnectRequest) (k8sconn.Credentials, error) {
	if req.GKE == nil || req.Server == "" || req.CA == "" || req.Kubeconfig != "" || req.Token != "" || req.EKS != nil || req.AKS != nil {
		return k8sconn.Credentials{}, errors.New("a gke connect needs the gke object, a server and a ca, and no kubeconfig, token or eks object")
	}
	if _, err := k8sconn.ParseServer(req.Server); err != nil {
		return k8sconn.Credentials{}, err
	}
	if !x509.NewCertPool().AppendCertsFromPEM([]byte(req.CA)) {
		return k8sconn.Credentials{}, errors.New("ca holds no pem certificate")
	}
	g, err := k8sconn.ParseGKEKey(req.GKE.ServiceAccountKey)
	if err != nil {
		return k8sconn.Credentials{}, err
	}
	g.MaskSecrets()
	return k8sconn.Credentials{Server: req.Server, CA: []byte(req.CA), GKE: &g}, nil
}

// k8sAKSCredsFromRequest needs a server and the cluster CA, since AKS uses a private CA.
func k8sAKSCredsFromRequest(req k8sConnectRequest) (k8sconn.Credentials, error) {
	if req.AKS == nil || req.Server == "" || req.CA == "" || req.Kubeconfig != "" || req.Token != "" || req.EKS != nil || req.GKE != nil {
		return k8sconn.Credentials{}, errors.New("an aks connect needs the aks object, a server and a ca, and no kubeconfig, token, eks or gke object")
	}
	if _, err := k8sconn.ParseServer(req.Server); err != nil {
		return k8sconn.Credentials{}, err
	}
	if !x509.NewCertPool().AppendCertsFromPEM([]byte(req.CA)) {
		return k8sconn.Credentials{}, errors.New("ca holds no pem certificate")
	}
	a := k8sconn.AKSCredentials{TenantID: req.AKS.TenantID, ClientID: req.AKS.ClientID, Secret: req.AKS.ClientSecret}
	if err := a.Validate(); err != nil {
		return k8sconn.Credentials{}, err
	}
	a.MaskSecrets()
	return k8sconn.Credentials{Server: req.Server, CA: []byte(req.CA), AKS: &a}, nil
}

func k8sAuthMode(c k8sconn.Credentials) string {
	if c.AKS != nil {
		return k8sAuthAKS
	}
	if c.GKE != nil {
		return k8sAuthGKE
	}
	if c.EKS != nil {
		return k8sAuthEKS
	}
	if c.Token != "" {
		return "token"
	}
	return "client_cert"
}

// caFingerprint is the sha256 of the first certificate, so the owner can compare it out of band.
func caFingerprint(caPEM []byte) string {
	block, _ := pem.Decode(caPEM)
	if block == nil {
		return ""
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

// loadK8sClient rebuilds a client from the stored credentials, for the test and read routes.
func (rt *Router) loadK8sClient(ctx context.Context, c store.K8sCluster) (*k8sconn.Client, error) {
	if c.Kind == store.K8sClusterKindAgent {
		return rt.newK8sRelayClient(ctx, c)
	}
	secrets, ok := rt.k8sSecrets()
	if !ok {
		return nil, errors.New("secrets store unavailable")
	}
	ns := store.K8sClusterSecretsKey(c.Name)
	// Only a missing value is optional. Any other failure must stop the request, or a lookup
	// error could drop the CA and fall back to the system roots.
	var loadErr error
	get := func(key string) string {
		v, err := secrets.Resolve(ctx, ns, key)
		if err != nil {
			if !errors.Is(err, secretsvc.ErrValueNotFound) && loadErr == nil {
				loadErr = errors.New("cluster credentials could not be loaded")
			}
			return ""
		}
		// Region, cluster name and key id are not secret and would mask ordinary log text.
		if key != k8sSecretAWSRegion && key != k8sSecretEKSCluster && key != k8sSecretAWSKeyID && key != k8sSecretGCPKey && key != k8sSecretAzureTenant && key != k8sSecretAzureClient {
			secretmask.Add(v)
		}
		return v
	}
	creds := k8sconn.Credentials{
		Server: c.Server, ServerName: c.ServerName, Token: get(k8sSecretToken),
		CA: []byte(get(k8sSecretCA)), ClientCert: []byte(get(k8sSecretClientCert)), ClientKey: []byte(get(k8sSecretClientKey)),
	}
	if loadErr != nil {
		return nil, loadErr
	}
	if c.CAFingerprint != "" && caFingerprint(creds.CA) != c.CAFingerprint {
		return nil, errors.New("stored ca does not match the connected fingerprint")
	}
	if len(creds.ClientCert) == 0 {
		creds.ClientCert, creds.ClientKey = nil, nil
	}
	if (c.AuthMode == k8sAuthEKS || c.AuthMode == k8sAuthGKE || c.AuthMode == k8sAuthAKS) && c.Kind != store.K8sClusterKindRemote {
		return nil, errors.New("an eks, gke or aks cluster must be kind remote")
	}
	if c.AuthMode == k8sAuthEKS {
		if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sEKSEnabled) {
			return nil, errK8sEKSOff
		}
		if !k8sconn.EKSHostAllowed(c.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sEKSAnyHost) {
			return nil, errors.New(k8sEKSHostMessage)
		}
		e := k8sconn.EKSCredentials{
			Region: get(k8sSecretAWSRegion), ClusterName: get(k8sSecretEKSCluster), KeyID: get(k8sSecretAWSKeyID),
			Secret: get(k8sSecretAWSSecret), SessionToken: get(k8sSecretAWSSession),
		}
		if loadErr != nil || e.Validate() != nil {
			return nil, errors.New("cluster credentials could not be loaded")
		}
		creds.EKS = &e
	}
	if c.AuthMode == k8sAuthGKE {
		if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sGKEEnabled) {
			return nil, errK8sGKEOff
		}
		if !k8sconn.GKEHostAllowed(c.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sGKEAnyHost) {
			return nil, errors.New(k8sGKEHostMessage)
		}
		g, err := k8sconn.ParseGKEKey(get(k8sSecretGCPKey))
		if loadErr != nil || err != nil {
			return nil, errors.New("cluster credentials could not be loaded")
		}
		g.MaskSecrets()
		creds.GKE = &g
	}
	if c.AuthMode == k8sAuthAKS {
		if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAKSEnabled) {
			return nil, errK8sAKSOff
		}
		if !k8sconn.AKSHostAllowed(c.Server) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyK8sAKSAnyHost) {
			return nil, errors.New(k8sAKSHostMessage)
		}
		a := k8sconn.AKSCredentials{TenantID: get(k8sSecretAzureTenant), ClientID: get(k8sSecretAzureClient), Secret: get(k8sSecretAzureSecret)}
		if loadErr != nil || a.Validate() != nil {
			return nil, errors.New("cluster credentials could not be loaded")
		}
		creds.AKS = &a
	}
	return rt.newK8sClient(ctx, c.Kind, creds)
}

// forgetAKSToken drops the cached token of a disconnected AKS cluster; failures only leave it to expire.
func (rt *Router) forgetAKSToken(ctx context.Context, secrets k8sClusterSecrets, c store.K8sCluster) {
	if c.AuthMode != k8sAuthAKS {
		return
	}
	ns := store.K8sClusterSecretsKey(c.Name)
	get := func(k string) string { v, _ := secrets.Resolve(ctx, ns, k); return v }
	k8sconn.AKSForget(k8sconn.AKSCredentials{
		TenantID: get(k8sSecretAzureTenant), ClientID: get(k8sSecretAzureClient), Secret: get(k8sSecretAzureSecret),
	})
}

// forgetGKEToken drops the cached token of a disconnected GKE cluster; failures only leave it to expire.
func (rt *Router) forgetGKEToken(ctx context.Context, secrets k8sClusterSecrets, c store.K8sCluster) {
	if c.AuthMode != k8sAuthGKE {
		return
	}
	v, _ := secrets.Resolve(ctx, store.K8sClusterSecretsKey(c.Name), k8sSecretGCPKey)
	if g, err := k8sconn.ParseGKEKey(v); err == nil {
		k8sconn.GKEForget(g)
	}
}

// forgetEKSToken drops the cached token of a disconnected EKS cluster; failures only leave it to expire.
func (rt *Router) forgetEKSToken(ctx context.Context, secrets k8sClusterSecrets, c store.K8sCluster) {
	if c.AuthMode != k8sAuthEKS {
		return
	}
	ns := store.K8sClusterSecretsKey(c.Name)
	get := func(k string) string { v, _ := secrets.Resolve(ctx, ns, k); return v }
	k8sconn.EKSForget(k8sconn.EKSCredentials{
		Region: get(k8sSecretAWSRegion), ClusterName: get(k8sSecretEKSCluster), KeyID: get(k8sSecretAWSKeyID),
		Secret: get(k8sSecretAWSSecret), SessionToken: get(k8sSecretAWSSession),
	})
}

// handleDisconnectK8sCluster skips the feature gate on purpose, so stored credentials can
// still be removed after k8s.clusters_enabled is turned off.
func (rt *Router) handleDisconnectK8sCluster(w http.ResponseWriter, r *http.Request) {
	if rt.k8sClusterRows == nil {
		writeError(w, http.StatusNotImplemented, "kubernetes clusters are not available on this store")
		return
	}
	name := r.PathValue("name")
	prev, err := rt.k8sClusterRows.GetK8sCluster(r.Context(), name)
	if errors.Is(err, store.ErrK8sClusterNotFound) {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get k8s cluster failed", err)
		return
	}
	// An agent cluster loses its node identity first, so a hostile or stale agent cannot keep a session.
	if prev.Kind == store.K8sClusterKindAgent && prev.AgentNodeID != "" {
		if err := rt.nodes.RevokeNodeCert(r.Context(), prev.AgentNodeID, time.Now()); err != nil && !errors.Is(err, store.ErrNodeNotFound) {
			rt.internalError(w, "api: revoke k8s agent node cert failed", err)
			return
		}
		if rt.nodeCerts.sessions != nil {
			rt.nodeCerts.sessions.Disconnect(prev.AgentNodeID)
		}
	}
	// Deployment rows go first and a failure keeps the cluster, so a reconnect under the
	// same name never inherits stale rows. Secrets follow, then the cluster row.
	if rt.k8sDeploymentRows != nil {
		if err := rt.k8sDeploymentRows.DeleteK8sDeploymentsForCluster(r.Context(), name); err != nil {
			rt.internalError(w, "api: delete k8s deployment records failed", err)
			return
		}
	}
	if secrets, ok := rt.k8sSecrets(); ok {
		rt.forgetEKSToken(r.Context(), secrets, prev)
		rt.forgetGKEToken(r.Context(), secrets, prev)
		rt.forgetAKSToken(r.Context(), secrets, prev)
		err := secrets.DeleteAll(r.Context(), store.K8sClusterSecretsKey(name))
		if err == nil {
			err = secrets.DeleteAll(r.Context(), k8sPullNamespace(name))
		}
		if err != nil {
			rt.internalError(w, "api: delete k8s credentials failed", err)
			return
		}
	}
	if err := rt.k8sClusterRows.DeleteK8sCluster(r.Context(), name); err != nil {
		rt.internalError(w, "api: delete k8s cluster failed", err)
		return
	}
	rt.auditK8sCluster(r, auditK8sClusterDisconnected, prev, http.StatusOK)
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) handleTestK8sCluster(w http.ResponseWriter, r *http.Request) {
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
	out := k8sTestResponse{Class: "unreachable"}
	if cl, err := rt.loadK8sClient(r.Context(), c); err == nil {
		review, rerr := cl.ReviewRules(r.Context(), "default")
		out.Class = classifyK8sError(rerr)
		out.OK = rerr == nil
		out.ClusterAdmin = rerr == nil && review.IsClusterAdmin()
	}
	_ = rt.k8sClusterRows.SetK8sClusterCheck(context.WithoutCancel(r.Context()), c.Name, out.Class, time.Now())
	rt.auditK8sCluster(r, auditK8sClusterTested, c, k8sClassStatus(out.Class))
	writeJSON(w, http.StatusOK, out)
}

// k8sClassStatus gives the audit row the status class of the cluster answer, not the route's.
func k8sClassStatus(class string) int {
	switch class {
	case "ok":
		return http.StatusOK
	case "unauthorized":
		return http.StatusUnauthorized
	case "forbidden":
		return http.StatusForbidden
	}
	return http.StatusBadGateway
}

func classifyK8sError(err error) string {
	var se *k8sconn.StatusError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &se) && (se.Code == http.StatusUnauthorized):
		return "unauthorized"
	case errors.As(err, &se) && se.Code == http.StatusForbidden:
		return "forbidden"
	case errors.As(err, &se):
		return "error"
	}
	return "unreachable"
}

func (rt *Router) auditK8sCluster(r *http.Request, action string, c store.K8sCluster, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: k8s cluster audit id failed", slog.String("error", err.Error()))
		return
	}
	ptype, pid, _, perr := rt.callerPrincipal(r)
	if perr != nil {
		ptype, pid = auditActorSystem, "unknown"
	}
	detail, _ := json.Marshal(map[string]string{"cluster": c.Name, "server": c.Server, "auth_mode": c.AuthMode})
	entry := store.AuditEntry{
		ID: id, ActorType: ptype, ActorID: pid, ActorName: pid, Ability: AbilityRoot, Method: r.Method,
		Path: k8sClustersPath + "/" + c.Name, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.UserAgent()),
		Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save k8s cluster audit failed", slog.String("action", action))
	}
}
