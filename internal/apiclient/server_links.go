package apiclient

import (
	"context"
	"net/http"
	"time"
)

const serverLinksPath = "/api/v1/server-links"

// ServerLinkGrant is one thing the other server may do here. Kind is status (Target is a project id) or
// deploy-existing (Target is an app name, Mode is ask or auto).
type ServerLinkGrant struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Mode   string `json:"mode,omitempty"`
}

// ServerLink is one link to another server.
type ServerLink struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Role             string            `json:"role"`
	Address          string            `json:"address,omitempty"`
	State            string            `json:"state"`
	StateReason      string            `json:"state_reason,omitempty"`
	PeerName         string            `json:"peer_name,omitempty"`
	PeerFingerprint  string            `json:"peer_fingerprint,omitempty"`
	Grants           []ServerLinkGrant `json:"grants"`
	PairingExpiresAt *time.Time        `json:"pairing_expires_at,omitempty"`
	LocalConfirmedAt *time.Time        `json:"local_confirmed_at,omitempty"`
	PeerConfirmedAt  *time.Time        `json:"peer_confirmed_at,omitempty"`
	CreatedBy        string            `json:"created_by"`
	CreatedAt        time.Time         `json:"created_at"`
	LastSeenAt       *time.Time        `json:"last_seen_at,omitempty"`
	// Connection is set for an active link.
	Connection *ServerLinkConnection `json:"connection,omitempty"`
	// PeerNoticePending is true for a revoked link whose other server was away and is told when it returns.
	PeerNoticePending bool `json:"peer_notice_pending,omitempty"`
}

// ServerLinkConnection is whether the other server is connected now, since when, and why not.
type ServerLinkConnection struct {
	Connected bool       `json:"connected"`
	Since     *time.Time `json:"since,omitempty"`
	Detail    string     `json:"detail,omitempty"`
}

// ServerLinkPeerApp is one app the other server shares.
type ServerLinkPeerApp struct {
	Project          string     `json:"project"`
	Name             string     `json:"name"`
	Health           string     `json:"health"`
	Version          string     `json:"version,omitempty"`
	LastDeployResult string     `json:"last_deploy_result,omitempty"`
	LastDeployAt     *time.Time `json:"last_deploy_at,omitempty"`
}

// ServerLinkPeerStatus is what the other server says about itself.
type ServerLinkPeerStatus struct {
	LinkID        string              `json:"link_id"`
	ServerVersion string              `json:"server_version,omitempty"`
	ObservedAt    *time.Time          `json:"observed_at,omitempty"`
	Apps          []ServerLinkPeerApp `json:"apps"`
	Truncated     bool                `json:"truncated"`
}

// ServerLinks lists the links and says whether linking can run now.
type ServerLinks struct {
	Available       bool         `json:"available"`
	Reason          string       `json:"reason,omitempty"`
	EmergencyLocked bool         `json:"emergency_locked"`
	Links           []ServerLink `json:"links"`
}

// ServerLinkPairing is what both admins compare before they confirm.
type ServerLinkPairing struct {
	Phrase          string `json:"phrase"`
	PeerName        string `json:"peer_name"`
	PeerFingerprint string `json:"peer_fingerprint"`
}

// ServerLinkInvitation carries the one-time invitation, shown once.
type ServerLinkInvitation struct {
	Link       ServerLink `json:"link"`
	Invitation string     `json:"invitation"`
}

// ServerLinkAccepted is the new link with the phrase to compare.
type ServerLinkAccepted struct {
	Link    ServerLink        `json:"link"`
	Pairing ServerLinkPairing `json:"pairing"`
}

type serverLinkBody struct {
	Name       string             `json:"name,omitempty"`
	Address    string             `json:"address,omitempty"`
	Invitation string             `json:"invitation,omitempty"`
	Phrase     string             `json:"phrase,omitempty"`
	Reason     string             `json:"reason,omitempty"`
	Grants     *[]ServerLinkGrant `json:"grants,omitempty"`
	StepUp     *StepUpProof       `json:"step_up,omitempty"`
}

func serverLinkPath(id, action string) string {
	// ref: 02a566c37a17
	p := serverLinksPath + "/" + PathEscape(id)
	if action != "" {
		p += "/" + action
	}
	return p
}

// grantList sends an empty list instead of null, which the server refuses.
func grantList(in []ServerLinkGrant) *[]ServerLinkGrant {
	if in == nil {
		in = []ServerLinkGrant{}
	}
	return &in
}

// ListServerLinks calls GET /api/v1/server-links.
func (c *Client) ListServerLinks(ctx context.Context) (ServerLinks, error) {
	return getJSON[ServerLinks](ctx, c, "/api/v1/server-links")
}

// GetServerLink calls GET /api/v1/server-links/{id}.
func (c *Client) GetServerLink(ctx context.Context, id string) (ServerLink, error) {
	return getJSON[ServerLink](ctx, c, serverLinkPath(id, ""))
}

// GetServerLinkStatus calls GET /api/v1/server-links/{id}/status, which asks the other server.
func (c *Client) GetServerLinkStatus(ctx context.Context, id string) (ServerLinkPeerStatus, error) {
	return getJSON[ServerLinkPeerStatus](ctx, c, serverLinkPath(id, "status"))
}

// GetServerLinkPairing calls GET /api/v1/server-links/{id}/pairing.
func (c *Client) GetServerLinkPairing(ctx context.Context, id string) (ServerLinkPairing, error) {
	return getJSON[ServerLinkPairing](ctx, c, serverLinkPath(id, "pairing"))
}

// InviteServerLink calls POST /api/v1/server-links/invitations.
func (c *Client) InviteServerLink(ctx context.Context, name, address string, proof *StepUpProof) (ServerLinkInvitation, error) {
	var out ServerLinkInvitation
	err := c.do(ctx, http.MethodPost, "/api/v1/server-links/invitations", serverLinkBody{Name: name, Address: address, StepUp: proof}, &out)
	return out, err
}

// AcceptServerLink calls POST /api/v1/server-links/accept.
func (c *Client) AcceptServerLink(ctx context.Context, name, invitation string, proof *StepUpProof) (ServerLinkAccepted, error) {
	var out ServerLinkAccepted
	err := c.do(ctx, http.MethodPost, "/api/v1/server-links/accept", serverLinkBody{Name: name, Invitation: invitation, StepUp: proof}, &out)
	return out, err
}

// ConfirmServerLink calls POST /api/v1/server-links/{id}/confirm.
func (c *Client) ConfirmServerLink(ctx context.Context, id, phrase string, grants []ServerLinkGrant, proof *StepUpProof) (ServerLink, error) {
	var out ServerLink
	err := c.do(ctx, http.MethodPost, serverLinkPath(id, "confirm"), serverLinkBody{Phrase: phrase, Grants: grantList(grants), StepUp: proof}, &out)
	return out, err
}

// SetServerLinkGrants calls PUT /api/v1/server-links/{id}/grants. An empty list removes all access.
func (c *Client) SetServerLinkGrants(ctx context.Context, id string, grants []ServerLinkGrant, proof *StepUpProof) (ServerLink, error) {
	var out ServerLink
	err := c.do(ctx, http.MethodPut, serverLinkPath(id, "grants"), serverLinkBody{Grants: grantList(grants), StepUp: proof}, &out)
	return out, err
}

// SuspendServerLink calls POST /api/v1/server-links/{id}/suspend.
func (c *Client) SuspendServerLink(ctx context.Context, id, reason string) (ServerLink, error) {
	var out ServerLink
	err := c.do(ctx, http.MethodPost, serverLinkPath(id, "suspend"), serverLinkBody{Reason: reason}, &out)
	return out, err
}

// ResumeServerLink calls POST /api/v1/server-links/{id}/resume.
func (c *Client) ResumeServerLink(ctx context.Context, id string, proof *StepUpProof) (ServerLink, error) {
	var out ServerLink
	err := c.do(ctx, http.MethodPost, serverLinkPath(id, "resume"), serverLinkBody{StepUp: proof}, &out)
	return out, err
}

// RevokeServerLink calls DELETE /api/v1/server-links/{id}.
func (c *Client) RevokeServerLink(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/server-links/"+PathEscape(id))
}
