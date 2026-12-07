package apiclient

import (
	"context"
	"net/http"
	"time"
)

// NodeCertResource mirrors internal/api's nodeCertResource.
type NodeCertResource struct {
	// State is ok, expiring, critical, expired, revoked, or unknown.
	State              string           `json:"state"`
	NotAfter           *time.Time       `json:"not_after,omitempty"`
	DaysRemaining      *int             `json:"days_remaining,omitempty"`
	RenewedAt          *time.Time       `json:"renewed_at,omitempty"`
	Generation         int              `json:"generation"`
	KeyOrigin          string           `json:"key_origin"`
	PreviousValidUntil *time.Time       `json:"previous_valid_until,omitempty"`
	RevokedAt          *time.Time       `json:"revoked_at,omitempty"`
	WarningDays        int              `json:"warning_days"`
	CriticalDays       int              `json:"critical_days"`
	Renewal            *NodeCertRenewal `json:"renewal,omitempty"`
}

// NodeCertRenewal mirrors internal/api's nodeCertRenewal.
type NodeCertRenewal struct {
	LastError           string     `json:"last_error"`
	FailedAt            *time.Time `json:"failed_at,omitempty"`
	NextRetryAt         *time.Time `json:"next_retry_at,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
}

// NodeAgentResource mirrors internal/api's nodeAgentResource.
type NodeAgentResource struct {
	Version             string     `json:"version,omitempty"`
	Commit              string     `json:"commit,omitempty"`
	OS                  string     `json:"os,omitempty"`
	Arch                string     `json:"arch,omitempty"`
	RuntimeKind         string     `json:"runtime_kind,omitempty"`
	ReportedAt          *time.Time `json:"reported_at,omitempty"`
	Outdated            bool       `json:"outdated"`
	MinVersion          string     `json:"min_version,omitempty"`
	ControlPlaneVersion string     `json:"control_plane_version"`
}

// NodeReenrollTokenResponse mirrors internal/api's reenrollTokenResponse:
// the only time the token is shown.
type NodeReenrollTokenResponse struct {
	Token         string    `json:"token"`
	NodeID        string    `json:"node_id"`
	ExpiresAt     time.Time `json:"expires_at"`
	CAFingerprint string    `json:"ca_fingerprint,omitempty"`
	AgentBinary   string    `json:"agent_binary"`
}

// CreateNodeReenrollToken calls POST /api/v1/nodes/{id}/reenroll-token.
func (c *Client) CreateNodeReenrollToken(ctx context.Context, id string) (NodeReenrollTokenResponse, error) {
	var out NodeReenrollTokenResponse
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/reenroll-token", nil, &out)
	return out, err
}

// RevokeNodeCert calls POST /api/v1/nodes/{id}/revoke-cert.
func (c *Client) RevokeNodeCert(ctx context.Context, id string) (NodeResource, error) {
	var out NodeResource
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/revoke-cert", nil, &out)
	return out, err
}

// GetNodeSSHHostKey calls GET /api/v1/nodes/{id}/ssh-host-key.
func (c *Client) GetNodeSSHHostKey(ctx context.Context, id string) (NodeSSHHostKey, error) {
	var out NodeSSHHostKey
	err := c.do(ctx, http.MethodGet, nodePath(id)+"/ssh-host-key", nil, &out)
	return out, err
}

// AcceptNodeSSHHostKey calls POST /api/v1/nodes/{id}/ssh-host-key/accept with the fingerprint the user confirmed.
func (c *Client) AcceptNodeSSHHostKey(ctx context.Context, id, fingerprint string, proof *StepUpProof) (NodeSSHHostKey, error) {
	var out NodeSSHHostKey
	body := map[string]any{"fingerprint": fingerprint, "step_up": proof}
	err := c.do(ctx, http.MethodPost, nodePath(id)+"/ssh-host-key/accept", body, &out)
	return out, err
}

// NodeCertFleetRow mirrors internal/api's nodeCertFleetRow.
type NodeCertFleetRow struct {
	Kind                string     `json:"kind"`
	NodeID              string     `json:"node_id,omitempty"`
	Name                string     `json:"name"`
	State               string     `json:"state"`
	NotAfter            *time.Time `json:"not_after,omitempty"`
	DaysRemaining       *int       `json:"days_remaining,omitempty"`
	RenewalState        string     `json:"renewal_state"`
	ConsecutiveFailures int        `json:"consecutive_failures,omitempty"`
	Fingerprint         string     `json:"fingerprint,omitempty"`
}

// NodeCertFleet mirrors internal/api's nodeCertFleetResponse.
type NodeCertFleet struct {
	WarningDays  int                `json:"warning_days"`
	CriticalDays int                `json:"critical_days"`
	Certificates []NodeCertFleetRow `json:"certificates"`
}

// NodeCertBulkRenewItem mirrors internal/api's nodeCertBulkRenewItem.
type NodeCertBulkRenewItem struct {
	NodeID string `json:"node_id"`
	Name   string `json:"name"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// NodeCertBulkRenew mirrors internal/api's nodeCertBulkRenewResponse.
type NodeCertBulkRenew struct {
	DryRun    bool                    `json:"dry_run"`
	Requested int                     `json:"requested"`
	Items     []NodeCertBulkRenewItem `json:"items"`
}

// ListNodeCertificates calls GET /api/v1/nodes/certificates.
func (c *Client) ListNodeCertificates(ctx context.Context) (NodeCertFleet, error) {
	var out NodeCertFleet
	err := c.do(ctx, http.MethodGet, "/api/v1/nodes/certificates", nil, &out)
	return out, err
}

// BulkRenewNodeCertificates calls POST /api/v1/nodes/certificates/renew.
func (c *Client) BulkRenewNodeCertificates(ctx context.Context, dryRun bool, nodeIDs []string) (NodeCertBulkRenew, error) {
	var out NodeCertBulkRenew
	body := map[string]any{"dry_run": dryRun}
	if len(nodeIDs) > 0 {
		body["node_ids"] = nodeIDs
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/nodes/certificates/renew", body, &out)
	return out, err
}
