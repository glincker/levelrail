package apiclient

import (
	"context"
	"strconv"
	"time"
)

// EgressProposalHost is one host the app was seen asking for.
type EgressProposalHost struct {
	Host           string    `json:"host"`
	Port           int       `json:"port"`
	Count          int       `json:"count"`
	FirstSeen      time.Time `json:"first_seen"`
	LastSeen       time.Time `json:"last_seen"`
	AlreadyAllowed bool      `json:"already_allowed"`
}

// EgressProposalSkipped is a name that was asked for but cannot be allowed, and why.
type EgressProposalSkipped struct {
	Name       string `json:"name"`
	ReasonCode string `json:"reason_code"`
}

// EgressProposal mirrors GET /api/v1/apps/{name}/egress-proposal.
type EgressProposal struct {
	App            string                  `json:"app"`
	State          string                  `json:"state"`
	OffReason      string                  `json:"off_reason,omitempty"`
	Days           int                     `json:"days"`
	RetentionHours int                     `json:"retention_hours"`
	CoveredHours   int                     `json:"covered_hours"`
	ObservedSince  *time.Time              `json:"observed_since"`
	ReadyAt        *time.Time              `json:"ready_at"`
	Warnings       []string                `json:"warnings"`
	Hosts          []EgressProposalHost    `json:"hosts"`
	Skipped        []EgressProposalSkipped `json:"skipped"`
	Truncated      int                     `json:"truncated"`
	CannotSee      []string                `json:"cannot_see"`
}

// AppEgressProposal reads the proposed allowlist; days 0 keeps the server's default.
func (c *Client) AppEgressProposal(ctx context.Context, name string, days int) (EgressProposal, error) {
	// ref: c5693d4df00e
	path := "/api/v1/apps/" + PathEscape(name) + "/egress-proposal"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[EgressProposal](ctx, c, path)
}
