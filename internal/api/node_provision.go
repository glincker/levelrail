package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// nodeProviderNames are the providers this control plane knows how to
// provision against. Adding a provider is a matter of an
// internal/provision.Provisioner implementation plus a new entry here.
var nodeProviderNames = []string{"hetzner", "digitalocean", "vultr", "linode", "hostinger", "aws", "azure", "gcp", "oracle"}

// unknownNodeProviderMessage is the shared "which providers exist" text
// every unknown-provider validation error uses, derived from
// nodeProviderNames so it can't drift from the list it describes.
func unknownNodeProviderMessage() string {
	return "unknown provider, want one of " + strings.Join(nodeProviderNames, ", ")
}

// nodeProvisionNameRe mirrors gitSourceDatabaseNamePattern's own
// convention: lowercase alphanumeric and hyphens, since this name also
// becomes the provider's own server hostname and the enrolling agent's
// APP_NODE_NAME.
var nodeProvisionNameRe = lazyre.New(`^[a-z][a-z0-9-]*$`)

var controlPlaneAddrRe = lazyre.New(`^[A-Za-z0-9.\-]+:[0-9]{1,5}$|^\[[0-9A-Fa-f:]+\]:[0-9]{1,5}$`)

// nodeProvisionCatalogTTL bounds how long a provider's region/size list
// is cached before the next request re-fetches it live: a technical
// cache lifetime for a slow-changing third-party catalog, not an
// operator-tunable policy threshold, the same reasoning nodeJoinTokenTTL
// gives for staying a constant.
const nodeProvisionCatalogTTL = 5 * time.Minute

// nodeProvisionTimeout is how long a provision can sit short of "ready"
// before it's reported as failed: real operator-tunable policy (some
// images take longer to enroll than others), so unlike the TTL above
// this is an env var.
const nodeProvisionTimeoutEnv = "APP_NODE_PROVISION_TIMEOUT"

const defaultNodeProvisionTimeout = 20 * time.Minute

// nodeProvisionJoinTokenTTL is how long the join token minted for a
// cloud provision stays redeemable: comfortably longer than
// defaultNodeProvisionTimeout, so a slow-booting VM (provider queue,
// Docker install, agent image pull) never silently loses its one-shot
// token before cloud-init even gets to redeem it. nodeJoinTokenTTL
// (nodes.go) stays 15 minutes for the manual flow, where an operator is
// watching and can mint a fresh one immediately if it lapses; here
// nobody is watching until the provision either succeeds or times out.
const nodeProvisionJoinTokenTTL = 60 * time.Minute

// NodeProvisioner is the surface internal/provision.Provisioner
// implementations satisfy: a narrow, consumer-defined interface so this
// package's own tests inject a fake instead of hitting a real cloud API.
type NodeProvisioner interface {
	ListRegions(ctx context.Context) ([]provision.Region, error)
	ListSizes(ctx context.Context, region string) ([]provision.Size, error)
	CreateServer(ctx context.Context, opts provision.CreateOpts) (serverID, ipAddr string, err error)
	GetServer(ctx context.Context, id string) (status provision.ServerStatus, ipAddr string, err error)
	DeleteServer(ctx context.Context, id string) error
}

// NodeProvisionerFactory builds a NodeProvisioner for a known provider
// name given its resolved API token. Overridable in this package's own
// tests via WithNodeProvisionerFactory, the same "seam, not an
// interface" shape gitSourceFetch/fetch already use elsewhere in this
// package.
type NodeProvisionerFactory func(provider, token string) (NodeProvisioner, error)

// defaultNodeProvisionerFactory is a Router method rather than a
// standalone function so the aws case can pass brand.Brand.ShortName
// through: AWS namespaces the security group it creates with it (the
// product name never appears in source, so it's passed in, not looked
// up, the convention internal/network.WithShortName establishes).
func (rt *Router) defaultNodeProvisionerFactory(provider, token string) (NodeProvisioner, error) {
	switch provider {
	case "hetzner":
		return provision.NewHetzner(token), nil
	case "digitalocean":
		return provision.NewDigitalOcean(token), nil
	case "vultr":
		return provision.NewVultr(token), nil
	case "linode":
		return provision.NewLinode(token), nil
	case providerHostinger:
		return hostingerNodeProvisioner{h: rt.newHostingerClient(context.Background(), token)}, nil
	case "aws":
		return provision.NewAWSFromToken(token, rt.brand.ShortName)
	case "azure":
		return provision.NewAzure(token)
	case "gcp":
		return provision.NewGCP(token)
	case "oracle":
		return rt.newOracleProvisioner(token)
	default:
		return nil, fmt.Errorf("unknown provider %q", provider)
	}
}

// NodeProvisionStore is the store surface the node provisioning handlers
// need.
type NodeProvisionStore interface {
	SaveNodeProvision(ctx context.Context, p store.NodeProvision) error
	SaveElasticNodeProvision(ctx context.Context, p store.NodeProvision) error
	BumpNodeProvisionLease(ctx context.Context, id string, expected int) (bool, error)
	GetNodeProvision(ctx context.Context, id string) (store.NodeProvision, error)
	ListNodeProvisions(ctx context.Context) ([]store.NodeProvision, error)
	UpdateNodeProvisionStatus(ctx context.Context, id, status, providerServerID, ipAddress, nodeID, failureReason string, updatedAt time.Time) error
	SetNodeProvisionDeleteAccepted(ctx context.Context, id string, at time.Time) error
}

// NodeProviderSecrets is the surface the node provider credential
// handlers need from internal/secrets.Manager: unlike CloudflareDNSSecrets
// (write-only from this package's own perspective), this package does
// call Resolve, to authenticate the live provider API calls
// handleCreateNodeProvision and the catalog handlers below make.
// *secrets.Manager satisfies this structurally.
type NodeProviderSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

type providerCatalogEntry struct {
	expires time.Time
	regions []provision.Region
	sizes   map[string][]provision.Size
}

// providerCatalogCache holds the brief, in-memory, per-provider region/
// size cache nodeProviderCatalogTTL bounds. Not persisted: losing it on
// restart just means the next request re-fetches live, the same cost as
// a cold cache entry.
type providerCatalogCache struct {
	mu      sync.Mutex
	entries map[string]*providerCatalogEntry
}

func newProviderCatalogCache() *providerCatalogCache {
	return &providerCatalogCache{entries: map[string]*providerCatalogEntry{}}
}

func (c *providerCatalogCache) invalidate(provider string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, provider)
}

func isKnownNodeProvider(p string) bool {
	for _, name := range nodeProviderNames {
		if p == name {
			return true
		}
	}
	return false
}

type nodeProviderRegionResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// handleListNodeProviderRegions handles GET
// /api/v1/node-providers/{provider}/regions: live regions from the
// provider's own API, cached for nodeProvisionCatalogTTL.
func (rt *Router) handleListNodeProviderRegions(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if msg := rt.oracleDisabledMessage(r.Context(), provider); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	p, ok, status, msg := rt.resolveNodeProvisioner(r.Context(), provider)
	if !ok {
		writeError(w, status, msg)
		return
	}

	rt.nodeProviderCatalog.mu.Lock()
	entry, cached := rt.nodeProviderCatalog.entries[provider]
	if cached && time.Now().Before(entry.expires) && entry.regions != nil {
		regions := entry.regions
		rt.nodeProviderCatalog.mu.Unlock()
		writeJSON(w, http.StatusOK, toNodeProviderRegionResources(regions))
		return
	}
	rt.nodeProviderCatalog.mu.Unlock()

	regions, err := p.ListRegions(r.Context())
	if err != nil {
		if rt.writeProviderScopeMissing(w, provider, "regions.read", err) {
			return
		}
		rt.logger.Error("api: list node provider regions failed", slog.String("provider", provider), slog.String("reason", providerErrorText(err)))
		writeError(w, http.StatusBadGateway, "could not reach the provider's API")
		return
	}
	rt.nodeProviderCatalog.mu.Lock()
	if entry == nil {
		entry = &providerCatalogEntry{sizes: map[string][]provision.Size{}}
		rt.nodeProviderCatalog.entries[provider] = entry
	}
	entry.regions = regions
	entry.expires = time.Now().Add(nodeProvisionCatalogTTL)
	rt.nodeProviderCatalog.mu.Unlock()

	writeJSON(w, http.StatusOK, toNodeProviderRegionResources(regions))
}

func toNodeProviderRegionResources(regions []provision.Region) []nodeProviderRegionResource {
	out := make([]nodeProviderRegionResource, 0, len(regions))
	for _, r := range regions {
		out = append(out, nodeProviderRegionResource{ID: r.ID, Name: r.Name})
	}
	return out
}

type nodeProviderSizeResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	VCPUs        int    `json:"vcpus"`
	MemoryMB     int    `json:"memory_mb"`
	DiskGB       int    `json:"disk_gb"`
	PriceMonthly string `json:"price_monthly,omitempty"`
	Currency     string `json:"currency,omitempty"`
}

// handleListNodeProviderSizes handles GET
// /api/v1/node-providers/{provider}/sizes?region=X: live sizes (with
// that region's own price when the provider returns one), cached for
// nodeProvisionCatalogTTL per (provider, region).
func (rt *Router) handleListNodeProviderSizes(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	region := r.URL.Query().Get("region")
	if msg := rt.oracleDisabledMessage(r.Context(), provider); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	p, ok, status, msg := rt.resolveNodeProvisioner(r.Context(), provider)
	if !ok {
		writeError(w, status, msg)
		return
	}

	rt.nodeProviderCatalog.mu.Lock()
	entry, cached := rt.nodeProviderCatalog.entries[provider]
	if cached && time.Now().Before(entry.expires) {
		if sizes, ok := entry.sizes[region]; ok {
			rt.nodeProviderCatalog.mu.Unlock()
			writeJSON(w, http.StatusOK, toNodeProviderSizeResources(sizes))
			return
		}
	}
	rt.nodeProviderCatalog.mu.Unlock()

	sizes, err := p.ListSizes(r.Context(), region)
	if err != nil {
		if rt.writeProviderScopeMissing(w, provider, "sizes.read", err) {
			return
		}
		rt.logger.Error("api: list node provider sizes failed", slog.String("provider", provider), slog.String("reason", providerErrorText(err)))
		writeError(w, http.StatusBadGateway, "could not reach the provider's API")
		return
	}
	rt.nodeProviderCatalog.mu.Lock()
	if entry == nil {
		entry = &providerCatalogEntry{sizes: map[string][]provision.Size{}}
		rt.nodeProviderCatalog.entries[provider] = entry
	}
	if entry.sizes == nil {
		entry.sizes = map[string][]provision.Size{}
	}
	entry.sizes[region] = sizes
	entry.expires = time.Now().Add(nodeProvisionCatalogTTL)
	rt.nodeProviderCatalog.mu.Unlock()

	writeJSON(w, http.StatusOK, toNodeProviderSizeResources(sizes))
}

func toNodeProviderSizeResources(sizes []provision.Size) []nodeProviderSizeResource {
	out := make([]nodeProviderSizeResource, 0, len(sizes))
	for _, s := range sizes {
		out = append(out, nodeProviderSizeResource{
			ID: s.ID, Name: s.Name, VCPUs: s.VCPUs, MemoryMB: s.Memory, DiskGB: s.Disk,
			PriceMonthly: s.PriceMonthly, Currency: s.Currency,
		})
	}
	return out
}

// resolveNodeProvisioner resolves provider's stored token and builds a
// NodeProvisioner from it, or reports the HTTP status/message a caller
// should return.
func (rt *Router) resolveNodeProvisioner(ctx context.Context, providerName string) (p NodeProvisioner, ok bool, status int, msg string) {
	return rt.resolveNodeProvisionerForAccount(ctx, providerName, "")
}

// nodeProvisionResource is the wire shape for a node provision.
type nodeProvisionResource struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	Region        string `json:"region"`
	Size          string `json:"size"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	IPAddress     string `json:"ip_address,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
	ServerID      string `json:"server_id,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
	// Lifecycle says in one word where the server is, with the reason and the next step when a delete did not finish.
	Lifecycle *serverLifecycle `json:"lifecycle,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
}

func toNodeProvisionResource(p store.NodeProvision) nodeProvisionResource {
	return nodeProvisionResource{
		ID: p.ID, Provider: p.Provider, Region: p.Region, Size: p.Size, Name: p.Name, Role: p.Role,
		Status: p.Status, IPAddress: p.IPAddress, NodeID: p.NodeID, ServerID: p.ProviderServerID, FailureReason: p.FailureReason,
		Lifecycle: provisionLifecycle(p), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

type createNodeProvisionRequest struct {
	Provider string `json:"provider"`
	Region   string `json:"region"`
	Size     string `json:"size"`
	Name     string `json:"name"`
	// Role is general or build. Empty defaults to general.
	Role string `json:"role"`
	// ControlPlaneAddr is the host:port the new server dials to reach
	// this control plane's agent gRPC listener. Required: this process
	// cannot reliably learn its own externally reachable address (NAT, a
	// separate public hostname), the same reason AddNodeDialog.tsx's own
	// manual join-token flow asks the operator for it rather than
	// guessing server-side.
	ControlPlaneAddr string `json:"control_plane_addr"`
	// AllowSSHInbound is aws-only (provision.CreateOpts.AllowSSHInbound):
	// other providers ignore it. Off by default.
	AllowSSHInbound bool `json:"allow_ssh_inbound,omitempty"`
	// AccountID names the cloud account whose credential builds the VM; empty uses the provider default.
	AccountID string `json:"account_id,omitempty"`
	// BootstrapScriptID optionally names a saved bootstrap script run after the built-in bootstrap.
	BootstrapScriptID string `json:"bootstrap_script_id,omitempty"`
	// TeamID names the team charged against its spend budget; the caller must belong to it. Needed only when several teams have a budget.
	TeamID string `json:"team_id,omitempty"`
}

// handleCreateNodeProvision handles POST /api/v1/nodes/provision: mints
// a join token through the same path handleCreateNodeJoinToken uses,
// creates a server at the provider with a cloud-init script that
// enrolls it, and records a node_provisions row a caller polls via
// handleGetNodeProvision.
func (rt *Router) handleCreateNodeProvision(w http.ResponseWriter, r *http.Request) {
	var req createNodeProvisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !rt.isKnownProviderID(r.Context(), req.Provider) {
		writeError(w, http.StatusBadRequest, unknownNodeProviderMessage())
		return
	}
	if req.Region == "" || req.Size == "" {
		writeError(w, http.StatusBadRequest, "region and size are required")
		return
	}
	if !controlPlaneAddrRe.MatchString(req.ControlPlaneAddr) {
		writeError(w, http.StatusBadRequest, "control_plane_addr must be host:port")
		return
	}
	if !nodeProvisionNameRe.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must start with a lowercase letter and contain only lowercase letters, digits and hyphens")
		return
	}
	role, msg := normalizeNodeRole(req.Role)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	who, rfail := rt.requesterOrRefuse(r.Context(), r, req.Provider)
	if rfail != nil {
		rt.writeProvisionFailure(w, req.Provider, rfail)
		return
	}
	if msg := rt.createServersBlockedMessage(r.Context(), req.Provider, req.Region); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var notices []string
	rec, fail := rt.provisionNode(r.Context(), provisionInput{Req: req, Role: role, Actor: rt.nodeProviderActor(r), Requester: who, Notices: &notices})
	if fail != nil {
		rt.writeProvisionFailure(w, req.Provider, fail)
		return
	}
	if len(notices) > 0 {
		w.Header().Set("X-Spend-Warning", strings.Join(notices, ","))
	}
	writeJSON(w, http.StatusCreated, toNodeProvisionResource(rec))
}

// createServersBlockedMessage mirrors the dashboard's create gate: only a definite "off" refuses.
// Partial, unknown, a failed read and built in providers (no readiness matrix) all pass.
func (rt *Router) createServersBlockedMessage(ctx context.Context, provider, region string) string {
	if !rt.isPluginProvider(ctx, provider) {
		return ""
	}
	for _, c := range rt.regionCapabilityMatrix(ctx, provider, region) {
		if c.ID != plugin.CapServersCreateDelete || c.State != plugin.CapOff {
			continue
		}
		msg := "the connected " + provider + " credential cannot create servers"
		if len(c.Needs) > 0 {
			msg += ", it needs " + strings.Join(c.Needs, ", ")
		}
		return msg
	}
	return ""
}

// regionCapabilityMatrix reads readiness in the region being created in; anything unreadable gives no verdict.
func (rt *Router) regionCapabilityMatrix(ctx context.Context, provider, region string) []plugin.Capability {
	rec, err := rt.pluginRecord(ctx, provider)
	if err != nil {
		return nil
	}
	man, err := plugin.ParseManifest([]byte(rec.Manifest))
	if err != nil {
		return nil
	}
	p, perr := rt.resolvePluginProvisioner(ctx, provider, nil)
	if perr != nil {
		return nil
	}
	rp, ok := p.cloudPluginProvisioner.(readinessProvisioner)
	if !ok {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, nodeProviderTestTimeout)
	defer cancel()
	checks, err := rp.DescribeReadiness(cctx, region)
	if err != nil {
		rt.logger.Warn("api: create gate readiness read failed", slog.String("provider", provider), slog.String("reason", providerErrorText(err)))
		return nil
	}
	return plugin.BuildCapabilityMatrix(man, checks)
}

// normalizeNodeRole validates and normalizes a node provision's role
// field ("" defaults to "general"), shared by handleCreateNodeProvision
// and handleCreateSSHNodeProvision (node_ssh_provision.go) so the same
// general/build vocabulary and error wording can't drift between the
// cloud and SSH provisioning paths. msg is non-empty (and role unused)
// when role fails validation.
func normalizeNodeRole(role string) (normalized, msg string) {
	if role == "" {
		role = "general"
	}
	if role != "general" && role != "build" {
		return "", "role must be general or build"
	}
	return role, ""
}

// nodeNameTaken reports whether name is already used by an enrolled
// node, or by another cloud or SSH provision still able to enroll:
// refreshNodeProvision/refreshSSHNodeProvision (node_ssh_provision.go)
// each match an enrolling provision to a real node purely by Name, so a
// second provision (or a pre-existing node) reusing that name would let
// it report false readiness against an unrelated machine.
func (rt *Router) nodeNameTaken(ctx context.Context, name string) (bool, error) {
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return false, fmt.Errorf("list nodes: %w", err)
	}
	if _, ok := findNodeByName(nodes, name); ok {
		return true, nil
	}
	provisions, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return false, fmt.Errorf("list node provisions: %w", err)
	}
	for _, p := range provisions {
		if p.Name == name && p.Status != store.NodeProvisionStatusFailed && p.Status != store.NodeProvisionStatusDestroyed {
			return true, nil
		}
	}
	sshProvisions, err := rt.sshProvisions.ListSSHNodeProvisions(ctx)
	if err != nil {
		return false, fmt.Errorf("list ssh node provisions: %w", err)
	}
	for _, p := range sshProvisions {
		// A ready row is history: the node registry above already covers live names.
		if p.Name != name || p.Status == store.SSHNodeProvisionStatusReady || p.Status == store.SSHNodeProvisionStatusFailed {
			continue
		}
		if rt.refreshSSHNodeProvision(ctx, p).Status != store.SSHNodeProvisionStatusFailed {
			return true, nil
		}
	}
	return false, nil
}

// handleListNodeProvisions handles GET /api/v1/node-provisions: every
// provision, last known status. Deliberately not live-refreshed here
// (that's handleGetNodeProvision's job): refreshing every row on every
// list load would mean one provider API call per row per poll, the same
// N+1 concern nodeResource's own AlertStatus doc comment gives for why
// it's absent from the node list response too.
func (rt *Router) handleListNodeProvisions(w http.ResponseWriter, r *http.Request) {
	provisions, err := rt.nodeProvisions.ListNodeProvisions(r.Context())
	if err != nil {
		rt.internalError(w, "api: list node provisions failed", err)
		return
	}
	rt.reconcileStaleNodeProvisions(r.Context(), provisions)
	if fresh, err := rt.nodeProvisions.ListNodeProvisions(r.Context()); err == nil {
		provisions = fresh
	}
	out := make([]nodeProvisionResource, 0, len(provisions))
	for _, p := range provisions {
		out = append(out, toNodeProvisionResource(p))
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

// handleGetNodeProvision handles GET /api/v1/node-provisions/{id}:
// recomputes status live against the provider API and the real nodes
// table (by Name) before returning, the same "pull, not push" shape
// nodeCertAndAgent's own live re-evaluation uses.
func (rt *Router) handleGetNodeProvision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := rt.nodeProvisions.GetNodeProvision(r.Context(), id)
	if errors.Is(err, store.ErrNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "node provision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get node provision failed", err, slog.String("provision_id", id))
		return
	}

	if nodeProvisionSettled(p.Status) {
		writeJSON(w, http.StatusOK, toNodeProvisionResource(p))
		return
	}

	updated := rt.refreshNodeProvision(r.Context(), p)
	writeJSON(w, http.StatusOK, toNodeProvisionResource(updated))
}

// refreshNodeProvision re-evaluates one non-terminal provision against
// the provider API and the node registry, persisting any change. Errors
// talking to the provider are logged and otherwise swallowed: a
// transient network blip must not flip a provision to failed, it should
// just be retried on the next poll.
func (rt *Router) refreshNodeProvision(ctx context.Context, p store.NodeProvision) store.NodeProvision {
	if nodes, err := rt.nodes.ListNodes(ctx); err == nil {
		if n, ok := findProvisionedNode(nodes, p.Name, p.CreatedAt); ok {
			// Enrollment (internal/agent/server.go, frozen) always sets
			// AcceptsAppWorkloads true and leaves AcceptsBuildWorkloads
			// false, with no way to carry the operator's chosen Role
			// through the join-token exchange itself: apply it here,
			// the first point after enrollment this handler controls.
			acceptsApp, acceptsBuild := p.Role != "build", p.Role == "build"
			if werr := rt.nodes.UpdateNodeWorkloads(ctx, n.ID, acceptsApp, acceptsBuild); werr != nil {
				rt.logger.Error("api: node provision: apply role to node failed", slog.String("provision_id", p.ID), slog.String("node_id", n.ID), slog.String("error", werr.Error()))
				return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusEnrolling, p.IPAddress, "", "node enrolled but its role could not be applied yet, retrying: "+werr.Error())
			}
			rt.fillProvisionedDomain(ctx, p, n)
			return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusReady, p.IPAddress, n.ID, "")
		}
	} else {
		rt.logger.Warn("api: node provision: list nodes failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		// Without the node list the server may already be enrolled, so nothing is timed out or deleted.
		return p
	}

	if timeout := rt.nodeProvisionTimeout(ctx); time.Since(p.CreatedAt) > timeout {
		if p.Status == store.NodeProvisionStatusCreating && p.ProviderServerID == "" {
			if time.Since(p.CreatedAt) <= timeout+envDurationOr(nodeProvisionCreateTimeoutEnv, defaultNodeProvisionCreateTimeout) {
				return p
			}
			return rt.failUnrecordedCreate(ctx, p)
		}
		reason := fmt.Sprintf("timed out after %s waiting for the node to enroll", timeout)
		if p.ProviderServerID != "" {
			gone, kept := rt.deleteUnenrolledServer(ctx, p)
			switch {
			case gone:
				reason += provisionServerDeletedNote
			case kept == serverKeptRemoving:
				reason = withKeptNote(reason, kept)
			default:
				// Nothing was deleted, so the row stays open: a node that enrolls late still wins.
				// Written even when nothing changed: UpdatedAt spaces out the next try.
				return rt.writeNodeProvisionUpdate(ctx, p, p.Status, p.IPAddress, "", withKeptNote(reason, kept))
			}
		}
		return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusFailed, p.IPAddress, "", reason)
	}

	provisioner, ok, _, _ := rt.resolveProvisionerForRow(ctx, p)
	if !ok || p.ProviderServerID == "" {
		return p
	}
	serverStatus, ipAddr, err := provisioner.GetServer(ctx, p.ProviderServerID)
	if err != nil {
		rt.logger.Warn("api: node provision: get server failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		return p
	}
	if ipAddr == "" {
		ipAddr = p.IPAddress
	}

	switch serverStatus {
	case provision.ServerStatusRunning:
		// The server is up but the agent hasn't reported in yet: no
		// signal from inside the VM distinguishes "still running
		// cloud-init" from "waiting to dial the control plane", so
		// this control plane only ever reports "enrolling" here, never
		// the finer-grained "installing" store.NodeProvisionStatus also
		// defines for a future agent-reported signal to use.
		return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusEnrolling, ipAddr, "", "")
	case provision.ServerStatusError:
		// Deleted like the timeout path: an errored server still bills.
		reason := "the provider reports this server errored"
		if gone, kept := rt.deleteUnenrolledServer(ctx, p); gone {
			reason += provisionServerDeletedNote
		} else {
			reason = withKeptNote(reason, kept)
		}
		return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusFailed, ipAddr, "", reason)
	default:
		return rt.saveNodeProvisionUpdate(ctx, p, store.NodeProvisionStatusBooting, ipAddr, "", "")
	}
}

// saveNodeProvisionUpdate persists a refresh result only while the row is
// still unsettled, so a stale poll can never overwrite a destroy or a result.
func (rt *Router) saveNodeProvisionUpdate(ctx context.Context, p store.NodeProvision, status, ipAddr, nodeID, failureReason string) store.NodeProvision {
	if status == p.Status && ipAddr == p.IPAddress && nodeID == p.NodeID && failureReason == p.FailureReason {
		return p
	}
	return rt.writeNodeProvisionUpdate(ctx, p, status, ipAddr, nodeID, failureReason)
}

func (rt *Router) writeNodeProvisionUpdate(ctx context.Context, p store.NodeProvision, status, ipAddr, nodeID, failureReason string) store.NodeProvision {
	cur, err := rt.transitionNodeProvision(ctx, p.ID, provisionNotSettled, status, p.ProviderServerID, ipAddr, nodeID, failureReason)
	if errors.Is(err, errProvisionStatusChanged) {
		return cur
	}
	if err != nil {
		rt.logger.Error("api: node provision: update status failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		return p
	}
	return cur
}

func (rt *Router) nodeProvisionTimeout(ctx context.Context) time.Duration {
	if rt.runtimeSettings == nil {
		return envDurationOr(nodeProvisionTimeoutEnv, defaultNodeProvisionTimeout)
	}
	return rt.tunableDuration(ctx, runtimesettings.KeyProvisionEnrollTimeout, nodeProvisionTimeoutEnv, defaultNodeProvisionTimeout)
}

// randomNodeProvisionID mirrors randomBackupTargetID/randomNodeJoinTokenID's
// exact shape: 9 random bytes, URL-safe base64, a short type prefix.
func randomNodeProvisionID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate node provision id: %w", err)
	}
	return "npv_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// fillProvisionedDomain stamps provider, region and zone on a freshly enrolled
// node, keeping any value the operator already set.
func (rt *Router) fillProvisionedDomain(ctx context.Context, p store.NodeProvision, n store.Node) {
	region, zone := provision.FailureDomain(p.Provider, p.Region)
	provider, region, zone := firstSet(n.Provider, p.Provider), firstSet(n.Region, region), firstSet(n.Zone, zone)
	if provider == n.Provider && region == n.Region && zone == n.Zone {
		return
	}
	if err := rt.nodes.UpdateNodeFailureDomain(ctx, n.ID, provider, region, zone); err != nil {
		rt.logger.Warn("api: node provision: fill failure domain failed", slog.String("provision_id", p.ID), slog.String("node_id", n.ID), slog.String("error", err.Error()))
	}
}

func firstSet(current, fallback string) string {
	if current != "" {
		return current
	}
	return fallback
}

// deleteOrphanedServer deletes the server of a create that failed and returns the failure text with the delete outcome.
// p carries the server id, which its stored row may not hold.
func (rt *Router) deleteOrphanedServer(ctx context.Context, provisioner NodeProvisioner, p store.NodeProvision, failure string) string {
	gone, err := rt.sendServerDelete(ctx, p, &confirmedServer{provisioner: provisioner, askedAt: p.CreatedAt}, false)
	switch {
	case err != nil:
		rt.logger.Error("api: node provision: delete orphaned server failed, it may still be running and billable", slog.String("provision_id", p.ID), slog.String("provider_server_id", p.ProviderServerID), slog.Int("provider_status", providerErrorStatus(err)))
		return withKeptNote(failure, serverDeleteFailed+providerErrorText(err)+". If it stays, delete server "+p.ProviderServerID+" in the provider console")
	case gone:
		return failure + provisionServerDeletedNote
	}
	return withKeptNote(failure, serverKeptRemoving)
}

// reconcileBatch bounds how many stale rows one list call may repair.
const reconcileBatch = 5

// reconcileStaleNodeProvisions runs on list and with the build runner loop: it fails Creating rows with no
// recorded server past the enroll timeout, retries the delete of any recorded
// server that a failed row still tracks, and finishes destroys cut off midway.
func (rt *Router) reconcileStaleNodeProvisions(ctx context.Context, rows []store.NodeProvision) {
	timeout := rt.nodeProvisionTimeout(ctx)
	grace := envDurationOr(nodeProvisionCreateTimeoutEnv, defaultNodeProvisionCreateTimeout)
	done := 0
	for _, p := range rows {
		if done >= reconcileBatch {
			return
		}
		if rt.reconcileStaleRow(ctx, p, timeout, grace) {
			done++
		}
	}
}

// reconcileStaleRow repairs one row and reports whether it did. A row that panics is logged and does not
// use up the batch, so it can never keep the other rows from their turn.
func (rt *Router) reconcileStaleRow(ctx context.Context, p store.NodeProvision, timeout, grace time.Duration) (repaired bool) {
	defer func() {
		if r := recover(); r != nil {
			repaired = false
			rt.logger.Error("api: node provision: reconcile panicked", slog.String("provision_id", p.ID), slog.Any("panic", r))
		}
	}()
	// The first try is immediate, later ones are spaced out.
	due := !serverDeleteTried(p) || time.Since(p.UpdatedAt) > grace
	switch {
	case p.Status == store.NodeProvisionStatusCreating && p.ProviderServerID == "" && time.Since(p.CreatedAt) > timeout+grace:
		rt.failUnrecordedCreate(ctx, p)
	case provisionServerLeaked(p) && due:
		rt.retryLeakedDelete(ctx, p)
	// The elastic worker resumes its own rows.
	case p.Status == store.NodeProvisionStatusDestroying && !p.Elastic && time.Since(p.UpdatedAt) > grace:
		rt.retryStuckDestroy(ctx, p)
	case !nodeProvisionSettled(p.Status) && due && p.ProviderServerID != "" && time.Since(p.CreatedAt) > timeout:
		rt.refreshNodeProvision(ctx, p)
	default:
		return false
	}
	return true
}

// failUnrecordedCreate keeps a create with no recorded id marked unknown, so its budget stays held.
func (rt *Router) failUnrecordedCreate(ctx context.Context, p store.NodeProvision) store.NodeProvision {
	reason := "the control plane stopped before the server was recorded, check the provider console for a server named " + p.Name + store.NodeProvisionOutcomeUnknownNote
	cur, err := rt.transitionNodeProvision(ctx, p.ID, func(c store.NodeProvision) bool {
		return c.Status == store.NodeProvisionStatusCreating && c.ProviderServerID == ""
	}, store.NodeProvisionStatusFailed, "", "", "", reason)
	if err != nil && !errors.Is(err, errProvisionStatusChanged) {
		rt.logger.Error("api: node provision: record unknown create failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		return p
	}
	return cur
}

// retryLeakedDelete never deletes a server whose node still reports in or holds workloads: a create can time out and still succeed.
func (rt *Router) retryLeakedDelete(ctx context.Context, p store.NodeProvision) {
	gone, kept := false, rt.refusalAfterAccept(ctx, p, rt.serverDeleteRefusal(ctx, p))
	if kept == "" {
		confirmed, fail := rt.confirmDestroy(ctx, p, false)
		gone, kept = rt.deleteOnce(ctx, p, confirmed, fail)
	}
	reason, nodeID := withoutKeptNote(p.FailureReason)+provisionServerDeletedNote, ""
	if !gone {
		nodeID = p.NodeID
		rt.logger.Warn("api: node provision: leaked server kept", slog.String("provision_id", p.ID), slog.String("reason", kept))
		reason = withKeptNote(p.FailureReason, kept)
	}
	// Written even when nothing changed: UpdatedAt spaces out the next try.
	_, err := rt.transitionNodeProvision(context.WithoutCancel(ctx), p.ID, provisionServerLeaked, store.NodeProvisionStatusFailed, "", p.IPAddress, nodeID, reason)
	switch {
	case err == nil && gone:
		rt.auditLeakedServerDelete(ctx, p)
	case err != nil && !errors.Is(err, errProvisionStatusChanged):
		rt.logger.Error("api: node provision: record leaked server failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
	}
}

// regionTagLookup is implemented by compiled in drivers that tag servers with the provision id.
type regionTagLookup interface {
	FindServerByTag(ctx context.Context, region, tag string) (string, error)
}

// findTaggedServer looks for an instance a failed create left behind, found by
// the provision id tag, so it can be deleted instead of billing unseen.
func (rt *Router) findTaggedServer(ctx context.Context, p NodeProvisioner, region, provisionID, failure string) (string, string) {
	if tl, ok := p.(tagLookup); ok {
		return rt.pluginTaggedServer(ctx, tl, provisionID, failure)
	}
	l, ok := p.(regionTagLookup)
	if !ok {
		return "", failure
	}
	id, err := l.FindServerByTag(ctx, region, provisionID)
	if err != nil {
		rt.logger.Error("api: node provision: orphan lookup failed", slog.String("provision_id", provisionID), slog.Int("provider_status", providerErrorStatus(err)))
		return "", failure + "; could not confirm no server was left, check the provider console for a server tagged " + provisionID
	}
	return id, failure
}
