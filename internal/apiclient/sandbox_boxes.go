package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// SandboxAccount is one connected sandbox provider account. It never carries the key.
type SandboxAccount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Login     string `json:"login"`
	CreatedAt string `json:"created_at"`
}

// SandboxAccounts mirrors GET /api/v1/sandbox/accounts.
type SandboxAccounts struct {
	Accounts []SandboxAccount `json:"accounts"`
}

// SandboxPlan mirrors GET /api/v1/sandbox/accounts/{id}/plan.
type SandboxPlan struct {
	Tier           string  `json:"tier"`
	CardRequired   bool    `json:"card_required"`
	BillingURL     string  `json:"billing_url"`
	MaxBoxes       int     `json:"max_boxes"`
	MaxBoxVCPUs    int     `json:"max_box_vcpus"`
	MaxBoxMemMiB   int     `json:"max_box_mem_mib"`
	MaxBoxDiskGiB  int     `json:"max_box_disk_gib"`
	BoxesInUse     int     `json:"boxes_in_use"`
	CostUSD        float64 `json:"cost_usd"`
	CreditsUSD     float64 `json:"credits_usd"`
	RemainingUSD   float64 `json:"remaining_usd"`
	PeriodEnd      string  `json:"period_end"`
	StartsIncluded int     `json:"starts_included"`
	StartsUsed     int     `json:"starts_used"`
}

// SandboxTemplate is one template; Available says whether the account's plan can use it.
type SandboxTemplate struct {
	ID          string `json:"id"`
	TemplateID  string `json:"template_id"`
	Version     string `json:"version"`
	Description string `json:"description"`
	OS          string `json:"os"`
	Default     bool   `json:"default"`
	Latest      bool   `json:"latest"`
	Available   bool   `json:"available"`
	Reason      string `json:"reason"`
}

// SandboxTemplates mirrors GET /api/v1/sandbox/accounts/{id}/templates.
type SandboxTemplates struct {
	Templates []SandboxTemplate `json:"templates"`
}

// SandboxOperation is one past change of a box.
type SandboxOperation struct {
	Type      string `json:"type"`
	State     string `json:"state"`
	Trigger   string `json:"trigger"`
	ErrorCode string `json:"error_code"`
	CreatedAt string `json:"created_at"`
}

// SandboxLogs is a box's console tail and recent operations.
type SandboxLogs struct {
	State              string             `json:"state"`
	Console            string             `json:"console"`
	ConsoleTruncated   bool               `json:"console_truncated"`
	ConsoleUnavailable string             `json:"console_unavailable"`
	Operations         []SandboxOperation `json:"operations"`
}

// SandboxBox is one box; Managed means this control plane created it.
type SandboxBox struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	DeleteAt  string `json:"delete_at"`
	Managed   bool   `json:"managed"`
}

// SandboxBoxes is an account's boxes and the limit on boxes created here.
type SandboxBoxes struct {
	Boxes              []SandboxBox `json:"boxes"`
	Limit              int          `json:"limit"`
	SnapshotPromptSecs int          `json:"snapshot_prompt_secs,omitempty"`
}

// SandboxExecResult is the outcome of one command.
type SandboxExecResult struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  int    `json:"exit_code"`
	TimedOut  bool   `json:"timed_out"`
	Truncated bool   `json:"truncated"`
}

// SandboxPort is a published port.
type SandboxPort struct {
	URL      string `json:"url"`
	Access   string `json:"access"`
	TokenURL string `json:"token_url"`
}

const sandboxAccountsPath = "/api/v1/sandbox/accounts"

func sandboxBoxPath(account, box, suffix, confirm string) string {
	// ref: 59624e2a8a58
	p := sandboxAccountsPath + "/" + url.PathEscape(account) + "/boxes"
	if box != "" {
		p += "/" + url.PathEscape(box) + suffix
	}
	if confirm != "" {
		p += "?confirm=" + url.QueryEscape(confirm)
	}
	return p
}

// ListSandboxAccounts calls GET /api/v1/sandbox/accounts.
func (c *Client) ListSandboxAccounts(ctx context.Context) (SandboxAccounts, error) {
	return getJSON[SandboxAccounts](ctx, c, sandboxAccountsPath)
}

// AddSandboxAccount checks the key with the provider and stores it.
func (c *Client) AddSandboxAccount(ctx context.Context, name, provider, apiKey string) (SandboxAccount, error) {
	var out SandboxAccount
	err := c.do(ctx, http.MethodPost, sandboxAccountsPath, map[string]any{"name": name, "provider": provider, "api_key": apiKey}, &out)
	return out, err
}

// RemoveSandboxAccount deletes an account and its stored key.
func (c *Client) RemoveSandboxAccount(ctx context.Context, id string) error {
	return c.del(ctx, sandboxAccountsPath+"/"+url.PathEscape(id))
}

// GetSandboxPlan reads an account's plan and usage.
func (c *Client) GetSandboxPlan(ctx context.Context, account string) (SandboxPlan, error) {
	return getJSON[SandboxPlan](ctx, c, sandboxAccountsPath+"/"+url.PathEscape(account)+"/plan")
}

// ListSandboxBoxes lists an account's boxes.
func (c *Client) ListSandboxBoxes(ctx context.Context, account string) (SandboxBoxes, error) {
	return getJSON[SandboxBoxes](ctx, c, sandboxBoxPath(account, "", "", ""))
}

// CreateSandboxBox creates a box; a zero ttl uses the server default.
func (c *Client) CreateSandboxBox(ctx context.Context, account, name, templateID string, ttlSeconds int) (SandboxBox, error) {
	var out SandboxBox
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, "", "", ""), map[string]any{"name": name, "template_id": templateID, "ttl_seconds": ttlSeconds}, &out)
	return out, err
}

// ExecSandboxBox runs one command. confirm is the box id, needed only for a box not created here.
func (c *Client) ExecSandboxBox(ctx context.Context, account, box, command string, timeoutSeconds int, confirm string) (SandboxExecResult, error) {
	var out SandboxExecResult
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/exec", confirm), map[string]any{"command": command, "timeout_seconds": timeoutSeconds}, &out)
	return out, err
}

// CloseSandboxPort stops publishing a port of a box.
func (c *Client) CloseSandboxPort(ctx context.Context, account, box string, port int, confirm string) error {
	return c.del(ctx, sandboxBoxPath(account, box, "/ports/"+strconv.Itoa(port), confirm))
}

// ExposeSandboxPort publishes a port; an empty access is private.
func (c *Client) ExposeSandboxPort(ctx context.Context, account, box string, port int, access, confirm string) (SandboxPort, error) {
	var out SandboxPort
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/ports", confirm), map[string]any{"port": port, "access": access}, &out)
	return out, err
}

// DeleteSandboxBox deletes a box.
func (c *Client) DeleteSandboxBox(ctx context.Context, account, box, confirm string) error {
	return c.del(ctx, sandboxBoxPath(account, box, "", confirm))
}

// ListSandboxTemplates lists the templates of an account.
func (c *Client) ListSandboxTemplates(ctx context.Context, account string) (SandboxTemplates, error) {
	return getJSON[SandboxTemplates](ctx, c, sandboxAccountsPath+"/"+url.PathEscape(account)+"/templates")
}

// PauseSandboxBox pauses a box.
func (c *Client) PauseSandboxBox(ctx context.Context, account, box, confirm string) (SandboxBox, error) {
	var out SandboxBox
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/pause", confirm), nil, &out)
	return out, err
}

// ResumeSandboxBox resumes a paused box.
func (c *Client) ResumeSandboxBox(ctx context.Context, account, box, confirm string) (SandboxBox, error) {
	var out SandboxBox
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/resume", confirm), nil, &out)
	return out, err
}

// GetSandboxBoxLogs reads a box's logs; a zero tail uses the server default.
func (c *Client) GetSandboxBoxLogs(ctx context.Context, account, box string, tail int, confirm string) (SandboxLogs, error) {
	q := url.Values{}
	if tail != 0 {
		q.Set("tail", strconv.Itoa(tail))
	}
	if confirm != "" {
		q.Set("confirm", confirm)
	}
	path := sandboxBoxPath(account, box, "/logs", "")
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[SandboxLogs](ctx, c, path)
}

// SandboxSnapshot is a saved box.
type SandboxSnapshot struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	SourceBoxID   string `json:"source_box_id"`
	CreatedAt     string `json:"created_at"`
	RootSizeBytes int64  `json:"root_size_bytes"`
	DataSizeBytes int64  `json:"data_size_bytes"`
}

// SandboxSnapshots mirrors GET /api/v1/sandbox/accounts/{id}/snapshots.
type SandboxSnapshots struct {
	Snapshots []SandboxSnapshot `json:"snapshots"`
}

// CreateSandboxBoxFromSnapshot creates a box from a snapshot; a zero ttl uses the server default.
func (c *Client) CreateSandboxBoxFromSnapshot(ctx context.Context, account, name, snapshotID string, ttlSeconds int) (SandboxBox, error) {
	return c.CreateSandboxBoxFromConfirmedSnapshot(ctx, account, name, snapshotID, ttlSeconds, "")
}

// CreateSandboxBoxFromConfirmedSnapshot also sends confirm, the snapshot id, which the server
// needs unless the snapshot's source box is one of ours.
func (c *Client) CreateSandboxBoxFromConfirmedSnapshot(ctx context.Context, account, name, snapshotID string, ttlSeconds int, confirm string) (SandboxBox, error) {
	var out SandboxBox
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, "", "", confirm), map[string]any{"name": name, "snapshot_id": snapshotID, "ttl_seconds": ttlSeconds}, &out)
	return out, err
}

// ForkSandboxBox copies a box into a new one.
func (c *Client) ForkSandboxBox(ctx context.Context, account, box, name string, ttlSeconds int, confirm string) (SandboxBox, error) {
	var out SandboxBox
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/fork", confirm), map[string]any{"name": name, "ttl_seconds": ttlSeconds}, &out)
	return out, err
}

// SaveSandboxSnapshot saves a box as a snapshot.
func (c *Client) SaveSandboxSnapshot(ctx context.Context, account, box, name, confirm string) (SandboxSnapshot, error) {
	var out SandboxSnapshot
	err := c.do(ctx, http.MethodPost, sandboxBoxPath(account, box, "/snapshots", confirm), map[string]any{"name": name}, &out)
	return out, err
}

// ListSandboxSnapshots lists an account's snapshots.
func (c *Client) ListSandboxSnapshots(ctx context.Context, account string) (SandboxSnapshots, error) {
	return getJSON[SandboxSnapshots](ctx, c, sandboxAccountsPath+"/"+url.PathEscape(account)+"/snapshots")
}

// DeleteSandboxSnapshot deletes a snapshot; confirm is its id.
func (c *Client) DeleteSandboxSnapshot(ctx context.Context, account, snapshot, confirm string) error {
	p := sandboxAccountsPath + "/" + url.PathEscape(account) + "/snapshots/" + url.PathEscape(snapshot)
	if confirm != "" {
		p += "?confirm=" + url.QueryEscape(confirm)
	}
	return c.del(ctx, p)
}
