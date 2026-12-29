package apiclient

import (
	"context"
	"fmt"
	"net/http"
)

// TriggerRestoreWithSafetyBackup backs up the current data first; a failed backup leaves the database untouched.
func (c *Client) TriggerRestoreWithSafetyBackup(ctx context.Context, name, backupID string) (RestoreHistoryResource, error) {
	// ref: b4460f237e55
	body := struct {
		BackupID     string `json:"backup_id"`
		SafetyBackup bool   `json:"safety_backup"`
	}{BackupID: backupID, SafetyBackup: true}
	var out RestoreHistoryResource
	if err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore", body, &out); err != nil {
		return RestoreHistoryResource{}, fmt.Errorf("trigger restore with safety backup: %w", err)
	}
	return out, nil
}

// TriggerRestoreWith is TriggerRestore with every option of the request.
func (c *Client) TriggerRestoreWith(ctx context.Context, name string, req TriggerRestoreRequest) (RestoreHistoryResource, error) {
	var out RestoreHistoryResource
	if err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore", req, &out); err != nil {
		return RestoreHistoryResource{}, fmt.Errorf("trigger restore: %w", err)
	}
	return out, nil
}
