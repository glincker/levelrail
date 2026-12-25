package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// NodeProviderResource mirrors internal/api's nodeProviderResource.
type NodeProviderResource struct {
	Provider string `json:"provider"`
	// ID, Source, Installed and the fields after them describe where the provider comes from:
	// builtin, an installed plugin or an installable listing.
	ID             string     `json:"id,omitempty"`
	Name           string     `json:"name,omitempty"`
	Source         string     `json:"source,omitempty"`
	Installed      bool       `json:"installed"`
	ContractOK     bool       `json:"contract_ok"`
	TrustTier      string     `json:"trust_tier,omitempty"`
	Publisher      string     `json:"publisher,omitempty"`
	EgressHosts    []string   `json:"egress_hosts,omitempty"`
	Abilities      []string   `json:"abilities,omitempty"`
	PluginState    string     `json:"plugin_state,omitempty"`
	HasToken       bool       `json:"has_token"`
	Status         string     `json:"status,omitempty"`
	Methods        []string   `json:"methods,omitempty"`
	Method         string     `json:"method,omitempty"`
	Label          string     `json:"label,omitempty"`
	Location       string     `json:"location,omitempty"`
	Notes          string     `json:"notes,omitempty"`
	ConnectedBy    string     `json:"connected_by,omitempty"`
	ConnectedAt    *time.Time `json:"connected_at,omitempty"`
	LastTestedAt   *time.Time `json:"last_tested_at,omitempty"`
	LastTestOK     *bool      `json:"last_test_ok,omitempty"`
	LastTestDetail string     `json:"last_test_detail,omitempty"`

	// CredentialModes are the ways a plugin provider can be connected; empty for built ins.
	CredentialModes []NodeProviderCredentialMode `json:"credential_modes,omitempty"`
	// CredentialMode is the mode id a connected plugin provider uses.
	CredentialMode string `json:"credential_mode,omitempty"`

	Capabilities *ProviderCapabilities `json:"capabilities,omitempty"`
}

// NodeProviderCredentialField is one input a credential mode asks for.
type NodeProviderCredentialField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Secret      bool   `json:"secret"`
	Required    bool   `json:"required"`
	Placeholder string `json:"placeholder,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

// NodeProviderCredentialMode is one way to connect a plugin provider.
type NodeProviderCredentialMode struct {
	ID          string                        `json:"id"`
	Label       string                        `json:"label"`
	Summary     string                        `json:"summary,omitempty"`
	Recommended bool                          `json:"recommended"`
	DocsURL     string                        `json:"docs_url,omitempty"`
	Fields      []NodeProviderCredentialField `json:"fields"`
}

// ProviderCapability mirrors internal/provision's Capability.
type ProviderCapability struct {
	ID         string    `json:"id"`
	Group      string    `json:"group"`
	State      string    `json:"state"`
	Evidence   string    `json:"evidence"`
	Needs      string    `json:"needs"`
	UsedBy     []string  `json:"used_by"`
	ObservedAt time.Time `json:"observed_at"`
}

// ProviderCapabilities mirrors internal/provision's ProviderCapabilities.
type ProviderCapabilities struct {
	Provider       string               `json:"provider"`
	AccountID      string               `json:"account_id"`
	Method         string               `json:"method"`
	CheckedAt      time.Time            `json:"checked_at"`
	Cached         bool                 `json:"cached"`
	NextCheckAt    *time.Time           `json:"next_check_at,omitempty"`
	LiveCheckError string               `json:"live_check_error,omitempty"`
	Capabilities   []ProviderCapability `json:"capabilities"`
}

// NodeProviderTestResult mirrors internal/api's nodeProviderTestResult.
type NodeProviderTestResult struct {
	OK       bool      `json:"ok"`
	Message  string    `json:"message"`
	TestedAt time.Time `json:"tested_at"`
	Code     string    `json:"code,omitempty"`
	Needs    string    `json:"needs,omitempty"`

	Capabilities *ProviderCapabilities `json:"capabilities,omitempty"`
}

// NodeProviderRegionResource mirrors internal/api's
// nodeProviderRegionResource.
type NodeProviderRegionResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NodeProviderSizeResource mirrors internal/api's nodeProviderSizeResource.
type NodeProviderSizeResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	VCPUs        int    `json:"vcpus"`
	MemoryMB     int    `json:"memory_mb"`
	DiskGB       int    `json:"disk_gb"`
	PriceMonthly string `json:"price_monthly,omitempty"`
	Currency     string `json:"currency,omitempty"`
}

// NodeProvisionResource mirrors internal/api's nodeProvisionResource.
type NodeProvisionResource struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	Region        string `json:"region"`
	Size          string `json:"size"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	IPAddress     string `json:"ip_address,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
	ServerID      string `json:"server_id,omitempty"` // the provider's id for the server
	FailureReason string `json:"failure_reason,omitempty"`
	// Lifecycle is where the server is, absent on a control plane that does not report it.
	Lifecycle *ServerLifecycle `json:"lifecycle,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
}

// ServerLifecycle mirrors internal/api's serverLifecycle: creating, enrolling, ready, offline, cordoned,
// draining, drained, deleting, delete_failed, failed or deleted.
type ServerLifecycle struct {
	State          string     `json:"state"`
	Since          *time.Time `json:"since,omitempty"`
	ProviderAnswer string     `json:"provider_answer,omitempty"`
	Reason         string     `json:"reason,omitempty"`
	NextStep       string     `json:"next_step,omitempty"`
	ProvisionID    string     `json:"provision_id,omitempty"`
}

// SetNodeProviderCredentialRequest is POST /api/v1/node-providers' body.
// The fields after Token mirror internal/api's own request struct and
// are aws-only: for hetzner/digitalocean, Token alone is the provider's
// bearer API token.
type SetNodeProviderCredentialRequest struct {
	Provider              string `json:"provider"`
	Token                 string `json:"token"`
	SecretAccessKey       string `json:"secret_access_key,omitempty"`
	SessionToken          string `json:"session_token,omitempty"`
	Region                string `json:"region,omitempty"`
	RoleARN               string `json:"role_arn,omitempty"`
	UseAmbientCredentials bool   `json:"use_ambient_credentials,omitempty"`
	Method                string `json:"method,omitempty"`
	Verify                bool   `json:"verify,omitempty"`
	Label                 string `json:"label,omitempty"`
	Location              string `json:"location,omitempty"`
	Notes                 string `json:"notes,omitempty"`
	// Credentials and Mode connect a provider plugin: the chosen mode's declared fields.
	Credentials map[string]string `json:"credentials,omitempty"`
	Mode        string            `json:"mode,omitempty"`
	// Oracle API key fields. The private key is sent once and never echoed back.
	TenancyOCID     string `json:"tenancy_ocid,omitempty"`
	UserOCID        string `json:"user_ocid,omitempty"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	PrivateKeyPEM   string `json:"private_key_pem,omitempty"`
	CompartmentOCID string `json:"compartment_ocid,omitempty"`
	SubnetOCID      string `json:"subnet_ocid,omitempty"`
}

// CreateNodeProvisionRequest is POST /api/v1/nodes/provision's body.
type CreateNodeProvisionRequest struct {
	Provider         string `json:"provider"`
	Region           string `json:"region"`
	Size             string `json:"size"`
	Name             string `json:"name"`
	Role             string `json:"role,omitempty"`
	ControlPlaneAddr string `json:"control_plane_addr"`
	// AllowSSHInbound is aws-only; other providers ignore it. Off by
	// default, matching this platform's no-inbound-ports architecture.
	AllowSSHInbound bool `json:"allow_ssh_inbound,omitempty"`
}

func nodeProvidersPath() string { return "/api/v1/node-providers" }

// ListNodeProviders calls GET /api/v1/node-providers.
func (c *Client) ListNodeProviders(ctx context.Context) ([]NodeProviderResource, error) {
	return getJSON[[]NodeProviderResource](ctx, c, nodeProvidersPath())
}

// SetNodeProviderCredential calls POST /api/v1/node-providers.
func (c *Client) SetNodeProviderCredential(ctx context.Context, req SetNodeProviderCredentialRequest) (NodeProviderResource, error) {
	var out NodeProviderResource
	err := c.do(ctx, http.MethodPost, nodeProvidersPath(), req, &out)
	return out, err
}

// TestNodeProvider calls POST /api/v1/node-providers/{provider}/test with
// no body, testing the stored credential.
func (c *Client) TestNodeProvider(ctx context.Context, provider string) (NodeProviderTestResult, error) {
	var out NodeProviderTestResult
	err := c.do(ctx, http.MethodPost, nodeProvidersPath()+"/"+PathEscape(provider)+"/test", nil, &out)
	return out, err
}

// DisconnectNodeProvider calls DELETE /api/v1/node-providers/{provider}.
func (c *Client) DisconnectNodeProvider(ctx context.Context, provider string) error {
	return c.del(ctx, nodeProvidersPath()+"/"+PathEscape(provider))
}

// ForceDisconnectNodeProvider disconnects even when backup targets still use the provider's key.
func (c *Client) ForceDisconnectNodeProvider(ctx context.Context, provider string) error {
	return c.del(ctx, nodeProvidersPath()+"/"+PathEscape(provider)+"?force=true")
}

// ListNodeProviderRegions calls GET /api/v1/node-providers/{provider}/regions.
func (c *Client) ListNodeProviderRegions(ctx context.Context, provider string) ([]NodeProviderRegionResource, error) {
	return getJSON[[]NodeProviderRegionResource](ctx, c, nodeProvidersPath()+"/"+PathEscape(provider)+"/regions")
}

// ListNodeProviderSizes calls GET
// /api/v1/node-providers/{provider}/sizes?region=X. region may be empty
// to list every size regardless of region.
func (c *Client) ListNodeProviderSizes(ctx context.Context, provider, region string) ([]NodeProviderSizeResource, error) {
	path := nodeProvidersPath() + "/" + PathEscape(provider) + "/sizes"
	if region != "" {
		path += "?region=" + url.QueryEscape(region)
	}
	return getJSON[[]NodeProviderSizeResource](ctx, c, path)
}

func nodeProvisionsPath() string { return "/api/v1/node-provisions" }

// CreateNodeProvision calls POST /api/v1/nodes/provision.
func (c *Client) CreateNodeProvision(ctx context.Context, req CreateNodeProvisionRequest) (NodeProvisionResource, error) {
	var out NodeProvisionResource
	err := c.do(ctx, http.MethodPost, "/api/v1/nodes/provision", req, &out)
	return out, err
}

// ListNodeProvisions calls GET /api/v1/node-provisions.
func (c *Client) ListNodeProvisions(ctx context.Context) ([]NodeProvisionResource, error) {
	return getJSON[[]NodeProvisionResource](ctx, c, nodeProvisionsPath())
}

// GetNodeProvision calls GET /api/v1/node-provisions/{id}.
func (c *Client) GetNodeProvision(ctx context.Context, id string) (NodeProvisionResource, error) {
	return getJSON[NodeProvisionResource](ctx, c, nodeProvisionsPath()+"/"+PathEscape(id))
}

// DestroyNodeProvision calls DELETE /api/v1/node-provisions/{id}. force
// adds ?force=true to destroy a server whose node still runs workloads. The
// status is "destroying" while the provider still lists the server.
func (c *Client) DestroyNodeProvision(ctx context.Context, id string, force bool) (NodeProvisionResource, error) {
	path := nodeProvisionsPath() + "/" + PathEscape(id)
	if force {
		path += "?force=true"
	}
	var out NodeProvisionResource
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}

// NodeProvisionUncheckedNote starts FailureReason when the budget was released without a provider check.
const NodeProvisionUncheckedNote = "released without a provider check"

// ConfirmNodeProvisionGone calls POST /api/v1/node-provisions/{id}/confirm-gone.
// consoleChecked states the caller found no server in the provider console; it applies only when the provider cannot be asked, including after its cloud account was deleted.
func (c *Client) ConfirmNodeProvisionGone(ctx context.Context, id string, consoleChecked bool) (NodeProvisionResource, error) {
	var out NodeProvisionResource
	var body any
	if consoleChecked {
		body = map[string]bool{"force_console_checked": true}
	}
	err := c.do(ctx, http.MethodPost, nodeProvisionsPath()+"/"+PathEscape(id)+"/confirm-gone", body, &out)
	return out, err
}

// GetNodeProviderCapabilities calls GET /api/v1/node-providers/{provider}/capabilities,
// with ?refresh=1 to force a new probe.
func (c *Client) GetNodeProviderCapabilities(ctx context.Context, provider string, refresh bool) (ProviderCapabilities, error) {
	path := nodeProvidersPath() + "/" + PathEscape(provider) + "/capabilities"
	if refresh {
		path += "?refresh=1"
	}
	return getJSON[ProviderCapabilities](ctx, c, path)
}

// NodeProviderHub is the loosely typed hub summary; the CLI prints named fields and passes the rest through.
type NodeProviderHub = map[string]any

// GetNodeProviderHub reads GET /api/v1/node-providers/{provider}/hub.
func (c *Client) GetNodeProviderHub(ctx context.Context, provider string) (NodeProviderHub, error) {
	return getJSON[NodeProviderHub](ctx, c, nodeProvidersPath()+"/"+PathEscape(provider)+"/hub")
}
