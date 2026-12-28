package apiclient

import (
	"context"
	"net/http"
)

// BackupContent is one logical database inside a backup.
type BackupContent struct {
	Database string `json:"database"`
	Main     bool   `json:"main"`
	Bytes    int64  `json:"bytes"`
	Logins   int    `json:"logins"`
	Checksum string `json:"checksum_sha256,omitempty"`
}

// TriggerRestoreDatabases is TriggerRestore limited to the named databases of the backup.
func (c *Client) TriggerRestoreDatabases(ctx context.Context, name, backupID string, safety bool, databases []string) (RestoreHistoryResource, error) {
	// ref: e8dfcc559604
	body := struct {
		BackupID     string   `json:"backup_id"`
		SafetyBackup bool     `json:"safety_backup,omitempty"`
		Databases    []string `json:"databases"`
	}{BackupID: backupID, SafetyBackup: safety, Databases: databases}
	var out RestoreHistoryResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore", body, &out)
	return out, err
}
