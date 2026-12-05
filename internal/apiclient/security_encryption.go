package apiclient

import (
	"context"
	"time"
)

// EncryptionRow is one path or resource in the encryption view.
type EncryptionRow struct {
	ID        string     `json:"id"`
	Name      string     `json:"name,omitempty"`
	Aspect    string     `json:"aspect,omitempty"`
	State     string     `json:"state"`
	Code      string     `json:"code"`
	Reason    string     `json:"reason"`
	HowTo     string     `json:"how_to,omitempty"`
	Link      string     `json:"link,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// EncryptionSection groups rows for one path; Total exceeds len(Rows) when bounded.
type EncryptionSection struct {
	ID    string          `json:"id"`
	Total int             `json:"total"`
	Rows  []EncryptionRow `json:"rows"`
}

// EncryptionReport mirrors GET /api/v1/security/encryption.
type EncryptionReport struct {
	CheckedAt time.Time           `json:"checked_at"`
	Sections  []EncryptionSection `json:"sections"`
}

// GetSecurityEncryption calls GET /api/v1/security/encryption.
func (c *Client) GetSecurityEncryption(ctx context.Context) (EncryptionReport, error) {
	// ref: a64003c82e97
	return getJSON[EncryptionReport](ctx, c, "/api/v1/security/encryption")
}
