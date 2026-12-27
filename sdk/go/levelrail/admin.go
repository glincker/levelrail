package levelrail

import "context"

// GetPendingChanges returns the saved changes of app that wait for a restart.
func (c *Client) GetPendingChanges(ctx context.Context, app string) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handlePendingChanges", []string{app}, nil, nil, &out)
	return out, err
}

// ListPendingChanges returns, under "apps", every app the token can deploy that waits for a restart.
func (c *Client) ListPendingChanges(ctx context.Context) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleFleetPendingChanges", nil, nil, nil, &out)
	return out, err
}

// ApplyPendingChanges restarts app so it picks up its saved changes. It does nothing when none wait.
func (c *Client) ApplyPendingChanges(ctx context.Context, app string) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleApplyPending", []string{app}, nil, Object{}, &out)
	return out, err
}

// CopyAlertRules copies the alert rules of app to targets. dryRun only reports what would be added.
func (c *Client) CopyAlertRules(ctx context.Context, app string, targets []string, dryRun bool) (Object, error) {
	var out Object
	body := Object{"targets": targets, "dry_run": dryRun}
	_, err := c.Invoke(ctx, "handleCopyAlertRules", []string{app}, nil, body, &out)
	return out, err
}

// PlanBackupTargetMove previews moving every app backup from one backup target to another.
// The result carries the plan_hash that MoveBackupTarget needs.
func (c *Client) PlanBackupTargetMove(ctx context.Context, from, to string) (Object, error) {
	var out Object
	body := Object{"to": to, "dry_run": true}
	_, err := c.Invoke(ctx, "handleMoveBackupTarget", []string{from}, nil, body, &out)
	return out, err
}

// MoveBackupTarget applies a previewed move. A stale planHash is rejected by the server.
func (c *Client) MoveBackupTarget(ctx context.Context, from, to, planHash string) (Object, error) {
	var out Object
	body := Object{"to": to, "plan_hash": planHash}
	_, err := c.Invoke(ctx, "handleMoveBackupTarget", []string{from}, nil, body, &out)
	return out, err
}

// PatchBatchServer names one previewed server of a multi server OS update.
type PatchBatchServer struct {
	NodeID    string `json:"node_id"`
	PreviewID string `json:"preview_id"`
}

// GetNodePatchBatch returns the running or last multi server update under "batch".
func (c *Client) GetNodePatchBatch(ctx context.Context) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleGetNodePatchBatch", nil, nil, nil, &out)
	return out, err
}

// StartNodePatchBatch installs OS updates on the previewed servers, one at a time.
// It sends the confirmation, so calling it starts the run.
func (c *Client) StartNodePatchBatch(ctx context.Context, servers []PatchBatchServer) (Object, error) {
	var out Object
	body := Object{"servers": servers, "confirm": true}
	_, err := c.Invoke(ctx, "handleStartNodePatchBatch", nil, nil, body, &out)
	return out, err
}

// StopNodePatchBatch lets the running server finish and starts no more.
func (c *Client) StopNodePatchBatch(ctx context.Context) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleStopNodePatchBatch", nil, nil, Object{}, &out)
	return out, err
}

// GetNodeOSUpdates returns whether OS updates are enabled and supported on a node.
func (c *Client) GetNodeOSUpdates(ctx context.Context, nodeID string) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleGetNodeOSUpdates", []string{nodeID}, nil, nil, &out)
	return out, err
}

// SetNodeOSUpdates opts a node in to or out of OS updates.
func (c *Client) SetNodeOSUpdates(ctx context.Context, nodeID string, enabled bool) (Object, error) {
	var out Object
	_, err := c.Invoke(ctx, "handleSetNodeOSUpdates", []string{nodeID}, nil, Object{"enabled": enabled}, &out)
	return out, err
}
