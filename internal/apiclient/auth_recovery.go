package apiclient

import (
	"context"
	"net/http"
	"time"
)

// RecoveryPath mirrors one entry of GET /api/v1/auth/recovery-status.
type RecoveryPath struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
	State string `json:"state"`
	Fix   string `json:"fix,omitempty"`
}

// RecoveryHostCommand names one offline recovery command.
type RecoveryHostCommand struct {
	Name  string `json:"name"`
	Usage string `json:"usage"`
}

// RecoveryStatus mirrors GET /api/v1/auth/recovery-status.
type RecoveryStatus struct {
	Level              string                `json:"level"`
	Paths              []RecoveryPath        `json:"paths"`
	Email              string                `json:"email,omitempty"`
	DeliveryVerifiedAt *time.Time            `json:"delivery_verified_at,omitempty"`
	HostCommands       []RecoveryHostCommand `json:"host_commands,omitempty"`
	Nudge              bool                  `json:"nudge"`
}

// RecoveryTestResult mirrors POST /api/v1/auth/recovery-status/test-email.
type RecoveryTestResult struct {
	To         string    `json:"to"`
	Provider   string    `json:"provider,omitempty"`
	VerifiedAt time.Time `json:"verified_at"`
}

// GetRecoveryStatus calls GET /api/v1/auth/recovery-status.
func (c *Client) GetRecoveryStatus(ctx context.Context) (RecoveryStatus, error) {
	// ref: a8c0284bad92
	return getJSON[RecoveryStatus](ctx, c, "/api/v1/auth/recovery-status")
}

// SendRecoveryTestEmail calls POST /api/v1/auth/recovery-status/test-email; the server mails the token owner's own address only.
func (c *Client) SendRecoveryTestEmail(ctx context.Context, proof *StepUpProof) (RecoveryTestResult, error) {
	var out RecoveryTestResult
	body := map[string]any{}
	if proof != nil {
		body["step_up"] = proof
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/auth/recovery-status/test-email", body, &out)
	return out, err
}
