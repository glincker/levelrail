package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const peerBackupsPath = "/api/v1/peer-backups"

// PeerBackupCode is a single use pairing code for another instance.
type PeerBackupCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

// PeerBackupClient is an instance allowed to store backups on this one.
type PeerBackupClient struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

// CreatePeerBackupCode calls POST /api/v1/peer-backups/codes.
func (c *Client) CreatePeerBackupCode(ctx context.Context, publicURL string) (PeerBackupCode, error) {
	// ref: 38e142630f93
	var out PeerBackupCode
	err := c.do(ctx, http.MethodPost, peerBackupsPath+"/codes", map[string]string{"url": publicURL}, &out)
	return out, err
}

// PairPeerBackupTarget calls POST /api/v1/backup-targets/pair-peer.
func (c *Client) PairPeerBackupTarget(ctx context.Context, name, code string) (BackupTargetResource, error) {
	var out BackupTargetResource
	err := c.do(ctx, http.MethodPost, backupTargetsCollectionPath()+"/pair-peer", map[string]string{"name": name, "code": code}, &out)
	return out, err
}

// ListPeerBackupClients calls GET /api/v1/peer-backups/clients.
func (c *Client) ListPeerBackupClients(ctx context.Context) ([]PeerBackupClient, error) {
	var out []PeerBackupClient
	err := c.do(ctx, http.MethodGet, peerBackupsPath+"/clients", nil, &out)
	return out, err
}

// RevokePeerBackupClient calls DELETE /api/v1/peer-backups/clients/{id}.
func (c *Client) RevokePeerBackupClient(ctx context.Context, id string, deleteFiles bool) error {
	path := peerBackupsPath + "/clients/" + url.PathEscape(id)
	if deleteFiles {
		path += "?delete_files=true"
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
