package apiclient

import (
	"context"
	"net/http"
	"time"
)

// UpgradeRehearsalRefusal is one reason a rehearsal did not start.
type UpgradeRehearsalRefusal struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// UpgradeRehearsal is one rehearsal of a major upgrade on a throwaway copy.
type UpgradeRehearsal struct {
	Database        string                    `json:"database"`
	Engine          string                    `json:"engine"`
	FromVersion     string                    `json:"from_version"`
	ToVersion       string                    `json:"to_version"`
	Status          string                    `json:"status"`
	BackupID        string                    `json:"backup_id,omitempty"`
	Refusals        []UpgradeRehearsalRefusal `json:"refusals,omitempty"`
	CopyName        string                    `json:"copy_name,omitempty"`
	FailedStep      string                    `json:"failed_step,omitempty"`
	Error           string                    `json:"error,omitempty"`
	RestoreDuration time.Duration             `json:"restore_duration_ns,omitempty"`
	UpgradeDuration time.Duration             `json:"upgrade_duration_ns,omitempty"`
	TotalDuration   time.Duration             `json:"total_duration_ns,omitempty"`
	CleanupError    string                    `json:"cleanup_error,omitempty"`
	StartedAt       time.Time                 `json:"started_at"`
}

func upgradeRehearsalPath(name string) string {
	// ref: 59d6c7c814ca
	return "/api/v1/databases/" + PathEscape(name) + "/upgrade-rehearsal"
}

// StartUpgradeRehearsal rehearses an upgrade of name to version.
func (c *Client) StartUpgradeRehearsal(ctx context.Context, name, version string) (UpgradeRehearsal, error) {
	var out UpgradeRehearsal
	err := c.do(ctx, http.MethodPost, upgradeRehearsalPath(name), map[string]string{"version": version}, &out)
	return out, err
}

// GetUpgradeRehearsal returns the latest rehearsal of name.
func (c *Client) GetUpgradeRehearsal(ctx context.Context, name string) (UpgradeRehearsal, error) {
	return getJSON[UpgradeRehearsal](ctx, c, upgradeRehearsalPath(name))
}

// CancelUpgradeRehearsal stops a running rehearsal of name.
func (c *Client) CancelUpgradeRehearsal(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, upgradeRehearsalPath(name), nil, nil)
}
