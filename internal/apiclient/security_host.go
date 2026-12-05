package apiclient

import "context"

// HostCheck mirrors one verdict of internal/hostdiag's hardening report.
type HostCheck struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Value  string `json:"value,omitempty"`
	Source string `json:"source,omitempty"`
}

// HostPlanStep is one manual fix step.
type HostPlanStep struct {
	ID       string   `json:"id"`
	Check    string   `json:"check"`
	Title    string   `json:"title"`
	Commands []string `json:"commands"`
}

// HostHardening mirrors GET /api/v1/security/host-hardening. Report and Plan
// are nil when the control plane has no host check.
type HostHardening struct {
	Available bool `json:"available"`
	Report    *struct {
		Distro string      `json:"distro,omitempty"`
		Family string      `json:"family,omitempty"`
		DropIn bool        `json:"drop_in"`
		Checks []HostCheck `json:"checks"`
	} `json:"report,omitempty"`
	Plan *struct {
		LockoutRisk bool           `json:"lockout_risk"`
		Warning     string         `json:"warning,omitempty"`
		Steps       []HostPlanStep `json:"steps"`
	} `json:"plan,omitempty"`
}

// GetHostHardening calls GET /api/v1/security/host-hardening.
func (c *Client) GetHostHardening(ctx context.Context) (HostHardening, error) {
	// ref: cc14a9dd7b8b
	return getJSON[HostHardening](ctx, c, "/api/v1/security/host-hardening")
}
