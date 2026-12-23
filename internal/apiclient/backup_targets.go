package apiclient

import (
	"context"
	"net/http"
)

// ConnectionBackupTargetRequest creates a backup target that takes its key from a saved
// connection, so it has no key fields to fill by accident.
type ConnectionBackupTargetRequest struct {
	Name               string `json:"name"`
	Provider           string `json:"provider"`
	Endpoint           string `json:"endpoint,omitempty"`
	Region             string `json:"region,omitempty"`
	Bucket             string `json:"bucket"`
	EncryptDumps       *bool  `json:"encrypt_dumps,omitempty"`
	IncrementalVolumes bool   `json:"incremental_volumes,omitempty"`
	// UseConnection is a ref from GET /api/v1/connections/compatible.
	UseConnection string `json:"use_connection"`
}

// ConnectionBackupTarget is a backup target plus where its key comes from.
type ConnectionBackupTarget struct {
	BackupTargetResource
	UsesConnection bool `json:"uses_connection"`
	// ConnectionRef is empty when the caller may not read the connection.
	ConnectionRef string   `json:"connection_ref,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`
}

// CreateBackupTargetFromConnection calls POST /api/v1/backup-targets with a connection reference.
func (c *Client) CreateBackupTargetFromConnection(ctx context.Context, req ConnectionBackupTargetRequest) (ConnectionBackupTarget, error) {
	// ref: a84a9f8b3136
	var out ConnectionBackupTarget
	err := c.do(ctx, http.MethodPost, backupTargetsCollectionPath(), req, &out)
	return out, err
}

// ConnectionBackupTargetUpdate switches an existing target to a saved connection's key.
type ConnectionBackupTargetUpdate struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint,omitempty"`
	Region   string `json:"region,omitempty"`
	Bucket   string `json:"bucket"`
	// UseConnection is a ref from GET /api/v1/connections/compatible.
	UseConnection string `json:"use_connection"`
}

// UpdateBackupTargetFromConnection calls PUT /api/v1/backup-targets/{id} with a connection reference.
func (c *Client) UpdateBackupTargetFromConnection(ctx context.Context, id string, req ConnectionBackupTargetUpdate) (ConnectionBackupTarget, error) {
	var out ConnectionBackupTarget
	err := c.do(ctx, http.MethodPut, backupTargetPath(id), req, &out)
	return out, err
}
